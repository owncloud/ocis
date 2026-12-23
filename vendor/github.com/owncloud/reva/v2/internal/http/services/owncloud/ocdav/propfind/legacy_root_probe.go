// Copyright 2018-2021 CERN
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// In applying this license, CERN does not waive the privileges and immunities
// granted to it by virtue of its status as an Intergovernmental Organization
// or submit itself to any jurisdiction.

package propfind

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/http"
	"strings"

	"github.com/owncloud/reva/v2/internal/http/services/owncloud/ocdav/net"
	"github.com/owncloud/reva/v2/pkg/appctx"
	ctxpkg "github.com/owncloud/reva/v2/pkg/ctx"
)

// maxLegacyRootProbeBodySize is the largest request body that is inspected for
// the legacy root probe. The desktop client sends about 120 bytes, anything
// bigger is not the probe and is passed on untouched.
const maxLegacyRootProbeBodySize = 1024

// HandleLegacyRootProbe answers the connection check of the ownCloud desktop
// client without accessing any storage.
//
// Every desktop client sends a PROPFIND with "Depth: 0" and
// "Prefer: return=minimal" for the single property DAV:getlastmodified to the
// root of the legacy webdav endpoint, about once per minute, only to find out
// whether its access token is still valid. The client only looks at the status
// code. Computing the properties of the legacy root needs a lookup of all spaces
// mounted below it, including every received share, which makes this check very
// expensive.
//
// A request of this shape is a status check, so it is answered, for an
// authenticated user only, with a 207 Multi-Status whose single response has a
// 200 OK status and no properties. The root does have a last modified time, so
// this deliberately leaves out a property that exists; clients that need it
// can send the request without "Prefer: return=minimal".
//
// Only exactly this request is answered. Any other request, including the same
// request without "Prefer: return=minimal" and other Depth 0 requests for the
// legacy root like quota lookups, is left to the regular handler. It returns true when the response has been written. When it
// returns false, the request body is restored so it can be read again.
func HandleLegacyRootProbe(w http.ResponseWriter, r *http.Request) bool {
	// the probe reports a successful login, so only answer it for an authenticated user
	if _, ok := ctxpkg.ContextGetUser(r.Context()); !ok {
		return false
	}
	if r.URL.Path != "/" && r.URL.Path != "" {
		return false
	}
	if r.Header.Get(net.HeaderDepth) != net.DepthZero.String() {
		return false
	}
	if net.ParsePrefer(r.Header.Get(net.HeaderPrefer))[net.HeaderPreferReturn] != "minimal" {
		return false
	}

	if r.Body == nil {
		return false
	}
	buf, err := io.ReadAll(io.LimitReader(r.Body, maxLegacyRootProbeBodySize+1))
	// restore the body for the regular handler, including anything that was not read
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(buf), r.Body), r.Body}
	if err != nil || len(buf) > maxLegacyRootProbeBodySize {
		return false
	}

	pf, status, err := ReadPropfind(bytes.NewReader(buf))
	if err != nil || status != 0 || !isLegacyRootProbe(pf) {
		return false
	}

	ctx := r.Context()
	baseURI, ok := ctx.Value(net.CtxKeyBaseURI).(string)
	if !ok {
		return false
	}

	response := &ResponseXML{
		Href:   net.EncodePath(strings.TrimSuffix(baseURI, "/") + "/"),
		Status: "HTTP/1.1 200 OK",
	}

	msr := NewMultiStatusResponseXML()
	msr.Responses = []*ResponseXML{response}
	body, err := xml.Marshal(msr)
	if err != nil {
		return false
	}

	appctx.GetLogger(ctx).Debug().Msg("answered legacy root probe without accessing storage")

	w.Header().Set(net.HeaderDav, "1, 3, extended-mkcol")
	w.Header().Set(net.HeaderContentType, "application/xml; charset=utf-8")
	// keep Vary values set by earlier middleware, like Origin from the cors middleware
	w.Header().Add(net.HeaderVary, net.HeaderPrefer)
	w.Header().Set(net.HeaderVary, strings.Join(w.Header().Values(net.HeaderVary), ", "))
	w.Header().Set(net.HeaderPreferenceApplied, "return=minimal")
	w.WriteHeader(http.StatusMultiStatus)
	if _, err := w.Write(body); err != nil {
		appctx.GetLogger(ctx).Err(err).Msg("error writing response")
	}
	return true
}

// isLegacyRootProbe returns true if the propfind requests exactly the property
// DAV:getlastmodified, which is what the desktop client sends.
func isLegacyRootProbe(pf XML) bool {
	return pf.Allprop == nil &&
		pf.Propname == nil &&
		len(pf.Prop) == 1 &&
		pf.Prop[0].Space == net.NsDav &&
		pf.Prop[0].Local == "getlastmodified"
}
