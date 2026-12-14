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

package registry

import (
	"github.com/owncloud/ocis/v2/reva/pkg/auth"
	"github.com/owncloud/ocis/v2/reva/pkg/auth/manager/appauth"
	"github.com/owncloud/ocis/v2/reva/pkg/auth/manager/ldap"
	"github.com/owncloud/ocis/v2/reva/pkg/auth/manager/machine"
	"github.com/owncloud/ocis/v2/reva/pkg/auth/manager/ocmshares"
	"github.com/owncloud/ocis/v2/reva/pkg/auth/manager/publicshares"
	"github.com/owncloud/ocis/v2/reva/pkg/auth/manager/serviceaccounts"
)

// NewFunc constructs a driver from its config.
type NewFunc func(map[string]interface{}) (auth.Manager, error)

// NewFuncs maps driver names to their constructors.
var NewFuncs = map[string]NewFunc{
	"appauth":         appauth.New,
	"ldap":            ldap.New,
	"machine":         machine.New,
	"ocmshares":       ocmshares.New,
	"publicshares":    publicshares.New,
	"serviceaccounts": serviceaccounts.New,
}
