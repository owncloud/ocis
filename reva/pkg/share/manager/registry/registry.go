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
	"github.com/owncloud/ocis/v2/reva/pkg/share"
	"github.com/owncloud/ocis/v2/reva/pkg/share/manager/cs3"
	"github.com/owncloud/ocis/v2/reva/pkg/share/manager/json"
	"github.com/owncloud/ocis/v2/reva/pkg/share/manager/jsoncs3"
)

// NewFunc constructs a driver from its config.
type NewFunc func(map[string]interface{}) (share.Manager, error)

// NewFuncs maps driver names to their constructors.
var NewFuncs = map[string]NewFunc{
	"cs3":     cs3.NewDefault,
	"json":    json.New,
	"jsoncs3": jsoncs3.NewDefault,
}
