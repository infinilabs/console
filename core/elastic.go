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
	log "github.com/cihub/seelog"
	rbac "infini.sh/console/core/security"
	"infini.sh/framework/core/api"
	httprouter "infini.sh/framework/core/api/router"
	"infini.sh/framework/core/radix"
	"infini.sh/framework/core/util"
	"net/http"
	"sort"
	"strings"
)

func (handler Handler) IndexRequired(h httprouter.Handle, route ...string) httprouter.Handle {

	return func(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
		if api.IsAuthEnable() {
			claims, err := rbac.ValidateLoginFromRequest(r)
			if err != nil {
				handler.WriteError(w, err.Error(), http.StatusUnauthorized)
				return
			}
			newRole := rbac.CombineUserRoles(claims.Roles)

			indexReq := rbac.NewIndexRequest(ps, route)

			err = rbac.ValidateIndex(indexReq, newRole)
			if err != nil {
				log.Warn("Console API index permission denied: method=", r.Method,
					", path=", r.URL.Path,
					", user_id=", claims.ShortUser.UserId,
					", login=", claims.ShortUser.Username,
					", roles=", claims.ShortUser.Roles,
					", cluster=", indexReq.Cluster,
					", index=", indexReq.Index,
					", privileges=", indexReq.Privilege,
					", reason=", err)
				handler.WriteError(w, err.Error(), http.StatusForbidden)
				return
			}
		}

		h(w, r, ps)
	}
}

func (handler Handler) ClusterRequired(h httprouter.Handle, route ...string) httprouter.Handle {

	return func(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {

		if api.IsAuthEnable() {
			claims, err := rbac.ValidateLoginFromRequest(r)
			if err != nil {
				handler.WriteError(w, err.Error(), http.StatusUnauthorized)
				return
			}
			//newRole := biz.CombineUserRoles(claims.Roles)
			clusterReq := rbac.NewClusterRequest(ps, route)
			newRole := rbac.CombineUserRoles(claims.Roles)
			err = rbac.ValidateCluster(clusterReq, newRole)
			if err != nil {
				log.Warn("Console API cluster privilege denied: method=", r.Method,
					", path=", r.URL.Path,
					", user_id=", claims.ShortUser.UserId,
					", login=", claims.ShortUser.Username,
					", roles=", claims.ShortUser.Roles,
					", cluster=", clusterReq.Cluster,
					", privileges=", clusterReq.Privilege,
					", reason=", err)
				handler.WriteError(w, err.Error(), http.StatusForbidden)
				return
			}
		}

		h(w, r, ps)
	}
}

func normalizeClusterIDs(clusterIDs []string) []string {
	if len(clusterIDs) == 0 {
		return nil
	}

	seen := map[string]struct{}{}
	normalized := make([]string, 0, len(clusterIDs))
	for _, clusterID := range clusterIDs {
		clusterID = strings.TrimSpace(clusterID)
		if clusterID == "" {
			continue
		}
		if _, ok := seen[clusterID]; ok {
			continue
		}
		seen[clusterID] = struct{}{}
		normalized = append(normalized, clusterID)
	}
	if len(normalized) == 0 {
		return nil
	}
	sort.Strings(normalized)
	return normalized
}

func buildClusterFilter(field string, clusterIDs []string) util.MapStr {
	clusterIDs = normalizeClusterIDs(clusterIDs)
	if len(clusterIDs) == 0 {
		return nil
	}
	return util.MapStr{
		"terms": util.MapStr{
			field: clusterIDs,
		},
	}
}

func (handler Handler) GetClusterFilter(r *http.Request, field string) (util.MapStr, bool) {
	if !api.IsAuthEnable() {
		return nil, true
	}
	hasAllPrivilege, clusterIds := rbac.GetCurrentUserCluster(r)
	if hasAllPrivilege {
		return nil, true
	}
	clusterIds = normalizeClusterIDs(clusterIds)
	if len(clusterIds) == 0 {
		return nil, false
	}
	return buildClusterFilter(field, clusterIds), false
}
func (handler Handler) GetAllowedClusters(r *http.Request) ([]string, bool) {
	if !api.IsAuthEnable() {
		return nil, true
	}
	hasAllPrivilege, clusterIds := rbac.GetCurrentUserCluster(r)
	return normalizeClusterIDs(clusterIds), hasAllPrivilege
}

func (handler Handler) GetAllowedIndices(r *http.Request, clusterID string) ([]string, bool) {
	if !api.IsAuthEnable() {
		return nil, true
	}
	hasAllPrivilege, indices := handler.GetCurrentUserClusterIndex(r, clusterID)
	if hasAllPrivilege {
		return nil, true
	}
	return indices, false
}

func (handler Handler) IsIndexAllowed(r *http.Request, clusterID string, indexName string) bool {
	if !api.IsAuthEnable() {
		return true
	}
	hasAllPrivilege, indices := handler.GetCurrentUserClusterIndex(r, clusterID)
	if hasAllPrivilege {
		return true
	}
	if len(indices) == 0 {
		return false
	}
	return radix.Compile(indices...).Match(indexName)
}

func (handler Handler) ValidateProxyRequest(req *http.Request, clusterID string) (bool, string, error) {
	if !api.IsAuthEnable() {
		return false, "", nil
	}
	claims, err := rbac.ValidateLoginFromRequest(req)
	if err != nil {
		return false, "", err
	}
	if util.StringInArray(claims.Roles, rbac.RoleAdminName) {
		return true, "", nil
	}

	permission, params, matched := rbac.SearchAPIPermission("elasticsearch", req.Method, req.URL.Path)
	if matched && permission != "" {

		newRole := rbac.CombineUserRoles(claims.Roles)
		if indexName, ok := params["index_name"]; ok {

			indexReq := rbac.IndexRequest{
				Cluster:   clusterID,
				Index:     indexName,
				Privilege: []string{permission},
			}

			err = rbac.ValidateIndex(indexReq, newRole)
			if err != nil {
				return false, permission, err
			}
		} else {
			clusterReq := rbac.ClusterRequest{
				Cluster:   clusterID,
				Privilege: []string{permission},
			}
			err = rbac.ValidateCluster(clusterReq, newRole)
			if err != nil {
				return false, permission, err
			}
		}
	}
	return false, permission, nil
}

func (handler Handler) GetCurrentUserIndex(req *http.Request) (bool, map[string][]string) {
	if !api.IsAuthEnable() {
		return true, nil
	}
	user, err := rbac.FromUserContext(req.Context())
	if err == nil && user != nil {
		roles := user.Roles
		var realIndex = map[string][]string{}
		for _, roleName := range roles {
			role, ok := rbac.RoleMap[roleName]
			if ok {
				for _, ic := range role.Privilege.Elasticsearch.Cluster.Resources {
					for _, ip := range role.Privilege.Elasticsearch.Index {
						if ic.ID == "*" && util.StringInArray(ip.Name, "*") {
							return true, nil
						}
						realIndex[ic.ID] = append(realIndex[ic.ID], ip.Name...)
					}
				}
			}
		}
		return false, realIndex
	}
	return false, nil
}

func (handler Handler) GetCurrentUserClusterIndex(req *http.Request, clusterID string) (bool, []string) {
	user, err := rbac.FromUserContext(req.Context())
	if err == nil && user != nil {
		return rbac.GetRoleIndex(user.Roles, clusterID)
	}
	return false, nil
}
