// Copyright 2018-2023 CERN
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

package ocmd

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	ocmcore "github.com/cs3org/go-cs3apis/cs3/ocm/core/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	ocm "github.com/cs3org/go-cs3apis/cs3/sharing/ocm/v1beta1"
	typesv1beta1 "github.com/cs3org/go-cs3apis/cs3/types/v1beta1"
	"github.com/go-chi/render"
	"github.com/owncloud/ocis/v2/reva/pkg/appctx"
	"github.com/owncloud/ocis/v2/reva/pkg/rgrpc/todo/pool"
	"github.com/owncloud/ocis/v2/reva/pkg/utils"
)

const (
	SHARE_UNSHARED          = "SHARE_UNSHARED"
	SHARE_CHANGE_PERMISSION = "SHARE_CHANGE_PERMISSION"
)

// var validate = validator.New()

type notifHandler struct {
	gatewaySelector      *pool.Selector[gateway.GatewayAPIClient]
	serviceAccountID     string
	serviceAccountSecret string
}

func (h *notifHandler) init(c *config) error {
	gatewaySelector, err := pool.GatewaySelector(c.GatewaySvc)
	if err != nil {
		return err
	}
	h.gatewaySelector = gatewaySelector
	h.serviceAccountID = c.ServiceAccountID
	h.serviceAccountSecret = c.ServiceAccountSecret

	return nil
}

// https://cs3org.github.io/OCM-API/docs.html?branch=develop&repo=OCM-API&user=cs3org#/paths/~1notifications/post
type notificationRequest struct {
	NotificationType string `json:"notificationType" validate:"required"`
	ResourceType     string `json:"resourceType" validate:"required"`
	// Identifier to identify the shared resource at the provider side. This is unique per provider such that if the same resource is shared twice, this providerId will not be repeated.
	ProviderId string `json:"providerId" validate:"required"`
	// Optional additional parameters, depending on the notification and the resource type.
	Notification *notification `json:"notification,omitempty"`
}

type notification struct {
	Owner        string    `json:"owner,omitempty"`
	Grantee      string    `json:"grantee,omitempty"`
	SharedSecret string    `json:"sharedSecret,omitempty"`
	Expiration   uint64    `json:"expiration,omitempty"`
	Protocols    Protocols `json:"protocol,omitempty" validate:"required"`
}

// ErrorMessageResponse is the response returned by the OCM API in case of an error.
// https://cs3org.github.io/OCM-API/docs.html?branch=develop&repo=OCM-API&user=cs3org#/paths/~1notifications/post
type ErrorMessageResponse struct {
	Message          string             `json:"message"`
	ValidationErrors []*ValidationError `json:"validationErrors,omitempty"`
}

// ValidationError is the payload for the validationErrors field in the ErrorMessageResponse.
type ValidationError struct {
	Name    string `json:"name"`
	Message string `json:"message"`
}

// Notifications dispatches any notifications received from remote OCM sites
// according to the specifications at:
// https://cs3org.github.io/OCM-API/docs.html?branch=v1.1.0&repo=OCM-API&user=cs3org#/paths/~1notifications/post
func (h *notifHandler) Notifications(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := appctx.GetLogger(ctx)
	req, err := getNotification(r)
	if err != nil {
		renderErrorBadRequest(w, r, http.StatusBadRequest, err.Error())
		return
	}

	log.Debug().Msgf("Received OCM notification: %+v", req)

	var status *rpc.Status
	if req.Notification.Grantee == "" {
		renderErrorBadRequest(w, r, http.StatusBadRequest, "grantee is required")
	}
	switch req.NotificationType {
	case SHARE_UNSHARED:
		status, err = h.handleShareUnshared(ctx, req)
		if err != nil {
			log.Err(err).Any("notificationRequest", req).Msg("error getting gateway client")
			renderErrorBadRequest(w, r, http.StatusInternalServerError, status.GetMessage())
		}
	case SHARE_CHANGE_PERMISSION:
		status, err = h.handleShareChangePermission(ctx, req)
		if err != nil {
			log.Err(err).Any("notificationRequest", req).Msg("error getting gateway client")
			renderErrorBadRequest(w, r, http.StatusInternalServerError, status.GetMessage())
		}
	default:
		renderErrorBadRequest(w, r, http.StatusBadRequest, "NotificationType "+req.NotificationType+" is not supported")
		return
	}
	// parse the response status
	switch status.GetCode() {
	case rpc.Code_CODE_OK:
		w.WriteHeader(http.StatusCreated)
		return
	case rpc.Code_CODE_INVALID_ARGUMENT:
		renderErrorBadRequest(w, r, http.StatusBadRequest, status.GetMessage())
		return
	case rpc.Code_CODE_UNAUTHENTICATED:
		w.WriteHeader(http.StatusUnauthorized)
		return
	case rpc.Code_CODE_PERMISSION_DENIED:
		w.WriteHeader(http.StatusForbidden)
		return
	default:
		log.Error().Str("code", status.GetCode().String()).Str("message", status.GetMessage()).Str("NotificationType", req.NotificationType).Msg("error handling notification")
		w.WriteHeader(http.StatusInternalServerError)
	}
}

func (h *notifHandler) handleShareUnshared(ctx context.Context, req *notificationRequest) (*rpc.Status, error) {
	gatewayClient, err := h.gatewaySelector.Next()
	if err != nil {
		return nil, fmt.Errorf("error getting gateway client: %w", err)
	}

	o := &typesv1beta1.Opaque{}
	utils.AppendPlainToOpaque(o, "grantee", req.Notification.Grantee)

	res, err := gatewayClient.DeleteOCMCoreShare(ctx, &ocmcore.DeleteOCMCoreShareRequest{
		Id:     req.ProviderId,
		Opaque: o,
	})
	if err != nil {
		return nil, fmt.Errorf("error calling DeleteOCMCoreShare: %w", err)
	}
	return res.GetStatus(), nil
}

// Current implementation supports only WebDAV protocol permissions update
func (h *notifHandler) handleShareChangePermission(ctx context.Context, req *notificationRequest) (*rpc.Status, error) {
	gatewayClient, err := h.gatewaySelector.Next()
	if err != nil {
		return nil, fmt.Errorf("error getting gateway client: %w", err)
	}

	if req.Notification == nil || req.Notification.Protocols == nil {
		return nil, fmt.Errorf("error getting protocols from notification")
	}

	// get the grantee user ID object
	granteeUser, err := getUserIDFromOCMUser(req.Notification.Grantee)
	if err != nil {
		return nil, fmt.Errorf("error getting grantee user id: %w", err)
	}

	// authenticate as a service account
	authCtx, err := utils.GetServiceUserContextWithContext(ctx, gatewayClient, h.serviceAccountID, h.serviceAccountSecret)
	if err != nil {
		return nil, fmt.Errorf("error authenticating as service account: %w", err)
	}
	ctx = authCtx

	o := &typesv1beta1.Opaque{}
	utils.AppendPlainToOpaque(o, "grantee", req.Notification.Grantee)
	utils.AppendPlainToOpaque(o, "resourceType", req.ResourceType)

	getRes, err := gatewayClient.GetReceivedOCMShare(ctx, &ocm.GetReceivedOCMShareRequest{
		Opaque: utils.AppendJSONToOpaque(nil, "userid", granteeUser),
		Ref: &ocm.ShareReference{
			Spec: &ocm.ShareReference_Id{
				Id: &ocm.ShareId{
					OpaqueId: req.ProviderId,
				},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("error getting received ocm share: %w", err)
	}
	if getRes.Status.Code != rpc.Code_CODE_OK {
		return getRes.Status, nil
	}

	share := getRes.Share
	newProtocols := getProtocols(req.Notification.Protocols, o)

	var newWebdav *ocm.WebDAVProtocol
	for _, p := range newProtocols {
		if wd := p.GetWebdavOptions(); wd != nil {
			newWebdav = wd
			break
		}
	}

	if newWebdav != nil && newWebdav.Permissions != nil {
		for _, p := range share.Protocols {
			if wd := p.GetWebdavOptions(); wd != nil {
				wd.Permissions = newWebdav.Permissions
				break
			}
		}
	}

	res, err := gatewayClient.UpdateOCMCoreShare(ctx, &ocmcore.UpdateOCMCoreShareRequest{
		OcmShareId: req.ProviderId,
		Protocols:  share.Protocols,
		Opaque:     o,
	})
	if err != nil {
		return nil, fmt.Errorf("error calling UpdateOCMCoreShare: %w", err)
	}
	return res.GetStatus(), nil
}

func getNotification(r *http.Request) (*notificationRequest, error) {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err == nil && contentType == "application/json" {
		n := &notificationRequest{}
		err := json.NewDecoder(r.Body).Decode(&n)
		if err != nil {
			return nil, err
		}
		return n, nil
	}
	return nil, err
}

func renderJSON(w http.ResponseWriter, r *http.Request, statusCode int, resp any) {
	render.Status(r, statusCode)
	render.JSON(w, r, resp)
}

func renderErrorBadRequest(w http.ResponseWriter, r *http.Request, statusCode int, message string) {
	resp := &ErrorMessageResponse{
		Message: "BAD_REQUEST",
		ValidationErrors: []*ValidationError{
			{
				Name:    "notification",
				Message: message,
			},
		},
	}
	renderJSON(w, r, http.StatusBadRequest, resp)
}
