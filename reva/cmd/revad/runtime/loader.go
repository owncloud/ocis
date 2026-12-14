// Copyright 2018-2021 CERN
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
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
package runtime

import (
	grpceventsmiddleware "github.com/owncloud/ocis/v2/reva/internal/grpc/interceptors/eventsmiddleware"
	grpcprometheus "github.com/owncloud/ocis/v2/reva/internal/grpc/interceptors/prometheus"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/applicationauth"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/appprovider"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/appregistry"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/authprovider"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/authregistry"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/gateway"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/groupprovider"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/ocmcore"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/ocminvitemanager"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/ocmproviderauthorizer"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/ocmshareprovider"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/permissions"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/publicshareprovider"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/publicstorageprovider"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/sharesstorageprovider"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/storageprovider"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/storageregistry"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/userprovider"
	"github.com/owncloud/ocis/v2/reva/internal/grpc/services/usershareprovider"
	httpcors "github.com/owncloud/ocis/v2/reva/internal/http/interceptors/cors"
	httpprometheus "github.com/owncloud/ocis/v2/reva/internal/http/interceptors/prometheus"
	httprequestid "github.com/owncloud/ocis/v2/reva/internal/http/interceptors/requestid"
	httpappprovider "github.com/owncloud/ocis/v2/reva/internal/http/services/appprovider"
	httparchiver "github.com/owncloud/ocis/v2/reva/internal/http/services/archiver"
	httpdatagateway "github.com/owncloud/ocis/v2/reva/internal/http/services/datagateway"
	httpdataprovider "github.com/owncloud/ocis/v2/reva/internal/http/services/dataprovider"
	httpocmd "github.com/owncloud/ocis/v2/reva/internal/http/services/ocmd"
	httpocdav "github.com/owncloud/ocis/v2/reva/internal/http/services/owncloud/ocdav"
	httpocs "github.com/owncloud/ocis/v2/reva/internal/http/services/owncloud/ocs"
	httpsciencemesh "github.com/owncloud/ocis/v2/reva/internal/http/services/sciencemesh"
	httpwellknown "github.com/owncloud/ocis/v2/reva/internal/http/services/wellknown"
	"github.com/owncloud/ocis/v2/reva/pkg/rgrpc"
	"github.com/owncloud/ocis/v2/reva/pkg/rhttp/global"
)

var grpcServices = map[string]rgrpc.NewService{
	"applicationauth":       applicationauth.New,
	"appprovider":           appprovider.New,
	"appregistry":           appregistry.New,
	"authprovider":          authprovider.New,
	"authregistry":          authregistry.New,
	"gateway":               gateway.New,
	"groupprovider":         groupprovider.New,
	"ocmcore":               ocmcore.New,
	"ocminvitemanager":      ocminvitemanager.New,
	"ocmproviderauthorizer": ocmproviderauthorizer.New,
	"ocmshareprovider":      ocmshareprovider.New,
	"permissions":           permissions.New,
	"publicshareprovider":   publicshareprovider.NewDefault,
	"publicstorageprovider": publicstorageprovider.New,
	"sharesstorageprovider": sharesstorageprovider.NewDefault,
	"storageprovider":       storageprovider.New,
	"storageregistry":       storageregistry.New,
	"userprovider":          userprovider.New,
	"usershareprovider":     usershareprovider.NewDefault,
}

var grpcInterceptors = map[string]rgrpc.NewUnaryInterceptor{
	"eventsmiddleware": grpceventsmiddleware.NewUnary,
	"prometheus":       grpcprometheus.NewUnary,
}

var httpServices = map[string]global.NewService{
	"appprovider":  httpappprovider.New,
	"archiver":     httparchiver.New,
	"datagateway":  httpdatagateway.New,
	"dataprovider": httpdataprovider.New,
	"ocmd":         httpocmd.New,
	"ocdav":        httpocdav.New,
	"ocs":          httpocs.New,
	"sciencemesh":  httpsciencemesh.New,
	"wellknown":    httpwellknown.New,
}

var httpMiddlewares = map[string]global.NewMiddleware{
	"cors":       httpcors.New,
	"prometheus": httpprometheus.New,
	"requestid":  httprequestid.New,
}
