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

package rhttp

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"time"

	"go.opencensus.io/plugin/ochttp"

	"github.com/owncloud/ocis/v2/reva/pkg/autoprop"
	ctxpkg "github.com/owncloud/ocis/v2/reva/pkg/ctx"
	"github.com/pkg/errors"
)

const (
	// maxIdleConnsPerHost is the number of idle connections that a client keeps
	// for each host.
	maxIdleConnsPerHost = 100
	// idleConnTimeout is the time after which a client closes an idle connection.
	idleConnTimeout = 30 * time.Second
)

// GetHTTPClient returns an http client with open census tracing support.
// TODO(labkode): harden it.
// https://medium.com/@nate510/don-t-use-go-s-default-http-client-4804cb19f779
func GetHTTPClient(opts ...Option) *http.Client {
	options := newOptions(opts...)

	httpClient := &http.Client{
		Timeout: options.Timeout,
		Transport: &ochttp.Transport{
			Base: autoprop.NewHttpRoundTripper(newTransport(options)),
		},
	}

	return httpClient
}

// newTransport returns the base transport of the client that GetHTTPClient returns.
func newTransport(options Options) *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DisableKeepAlives = options.DisableKeepAlive
	// The default of Go is 2 idle connections for each host. A client that
	// sends parallel requests to one host closes the extra connections after
	// each request and opens new ones. This wastes ports.
	tr.MaxIdleConnsPerHost = maxIdleConnsPerHost
	// Close idle connections before a server or a load balancer closes them.
	// The usual lowest idle timeout on the way is 60 seconds.
	tr.IdleConnTimeout = idleConnTimeout
	tr.TLSClientConfig = &tls.Config{
		MinVersion:         options.MinVersion,
		InsecureSkipVerify: options.Insecure,
	}
	return tr
}

// NewRequest creates an HTTP request that sets the token if it is passed in ctx.
func NewRequest(ctx context.Context, method, url string, body io.Reader) (*http.Request, error) {
	httpReq, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, errors.Wrap(err, "utils: error creating request")
	}

	// TODO(labkode): make header / auth configurable
	tkn, ok := ctxpkg.ContextGetToken(ctx)
	if ok {
		httpReq.Header.Set(ctxpkg.TokenHeader, tkn)
	}

	httpReq = httpReq.WithContext(ctx)
	return httpReq, nil
}
