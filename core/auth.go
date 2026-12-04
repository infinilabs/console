// Copyright (C) INFINI Labs & INFINI LIMITED.
//
// The INFINI Console is offered under the GNU Affero General Public License v3.0
// and as commercial software.
//
// For commercial licensing, contact us at:
//   - Website: infinilabs.com
//   - Email: hello@infini.ltd
//
// Open Source licensed under AGPL V3:
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <http://www.gnu.org/licenses/>.

package core

import (
	"context"
	"errors"
	"fmt"
	log "github.com/cihub/seelog"
	cerr "infini.sh/console/core/errors"
	"infini.sh/console/core/security"
	"infini.sh/framework/core/api"
	httprouter "infini.sh/framework/core/api/router"
	"infini.sh/framework/core/global"
	"infini.sh/framework/core/util"
	"net/http"
)

// Handler is the object of http handler
type Handler struct {
	api.Handler
}

func (handler Handler) WriteError(w http.ResponseWriter, err interface{}, status int) {
	if v, ok := err.(error); ok {
		if errors.Is(v, context.DeadlineExceeded) {
			handler.Handler.WriteError(w, cerr.New(cerr.ErrTypeRequestTimeout, "", err).Error(), status)
			return
		}
		handler.Handler.WriteError(w, v.Error(), status)
		return
	}
	handler.Handler.WriteError(w, fmt.Sprintf("%v", err), status)
}

func (handler Handler) RequireLogin(h httprouter.Handle) httprouter.Handle {
	return func(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {

		if api.IsAuthEnable() {
			claims, err := security.ValidateLoginFromRequest(r)
			if err != nil {
				handler.WriteError(w, err.Error(), http.StatusUnauthorized)
				return
			}
			r = r.WithContext(security.NewUserContext(r.Context(), claims))
		}

		h(w, r, ps)
	}
}

func (handler Handler) RequirePermission(h httprouter.Handle, permissions ...string) httprouter.Handle {
	return func(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {

		if global.Env().SetupRequired() {
			return
		}

		if api.IsAuthEnable() {
			claims, err := security.ValidateLoginFromRequest(r)
			if err != nil {
				handler.WriteError(w, err.Error(), http.StatusUnauthorized)
				return
			}
			err = security.ValidatePermission(claims, permissions)
			if err != nil {
				log.Warn("Console API permission denied: method=", r.Method,
					", path=", r.URL.Path,
					", user_id=", claims.ShortUser.UserId,
					", login=", claims.ShortUser.Username,
					", provider=", claims.ShortUser.Provider,
					", roles=", claims.ShortUser.Roles,
					", required_permissions=", permissions,
					", reason=", err)
				handler.WriteError(w, err.Error(), http.StatusForbidden)
				return
			}
			r = r.WithContext(security.NewUserContext(r.Context(), claims))
		}

		h(w, r, ps)
	}
}

func RequestUsesSecureTransport(req *http.Request) bool {
	return api.RequestUsesSecureTransport(req, api.SecureTransportOptions{TrustForwardHeaders: true})
}

func (handler Handler) RequireSecureTransport(h httprouter.Handle) httprouter.Handle {
	return handler.Handler.RequireSecureTransport(h, api.SecureTransportOptions{TrustForwardHeaders: true})
}

func RequireSecureTransport(h httprouter.Handle) httprouter.Handle {
	return api.RequireSecureTransport(h, api.SecureTransportOptions{TrustForwardHeaders: true})
}

func (handler Handler) RequireReplayProtection(h httprouter.Handle) httprouter.Handle {
	return handler.Handler.RequireReplayProtection(h)
}

func RequireReplayProtection(h httprouter.Handle) httprouter.Handle {
	return api.RequireReplayProtection(h)
}

func (handler Handler) RequireClusterPermission(h httprouter.Handle, permissions ...string) httprouter.Handle {
	return func(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {

		if api.IsAuthEnable() {
			id := ps.ByName("id")
			claims, err := security.ValidateLoginFromRequest(r)
			if err != nil {
				handler.WriteError(w, err.Error(), http.StatusUnauthorized)
				return
			}
			r = r.WithContext(security.NewUserContext(r.Context(), claims))
			hasAllPrivilege, clusterIDs := security.GetCurrentUserCluster(r)
			if !hasAllPrivilege && (len(clusterIDs) == 0 || !util.StringInArray(clusterIDs, id)) {
				w.WriteHeader(http.StatusForbidden)
				w.Write([]byte(http.StatusText(http.StatusForbidden)))
				return
			}
		}

		h(w, r, ps)
	}
}

func (handler Handler) GetCurrentUser(req *http.Request) string {
	if api.IsAuthEnable() {
		user, err := security.FromUserContext(req.Context())
		if err == nil && user != nil {
			return user.Username
		}
	}
	return ""
}
