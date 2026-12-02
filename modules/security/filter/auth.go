package filter

import (
	log "github.com/cihub/seelog"
	consolesecurity "infini.sh/console/core/security"
	"infini.sh/framework/core/api"
	common "infini.sh/framework/core/api/common"
	httprouter "infini.sh/framework/core/api/router"
	"infini.sh/framework/core/global"
	frameworksecurity "infini.sh/framework/core/security"
	"net/http"
)

func init() {
	api.RegisterUIFilter(&AuthFilter{})
}

type AuthFilter struct {
	api.Handler
}

func (f *AuthFilter) GetPriority() int {
	return 200
}

func (f *AuthFilter) ApplyFilter(
	method string,
	pattern string,
	options *api.HandlerOptions,
	next httprouter.Handle,
) httprouter.Handle {
	if options == nil || (!options.RequireLogin && !options.OptionLogin) || !common.IsAuthEnable() {
		log.Debug(method, ",", pattern, ",skip auth")
		return next
	}

	return func(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
		sessionUser, err := frameworksecurity.ValidateLogin(w, r)

		if global.Env().IsDebug {
			log.Debug(method, ",", pattern, ",", sessionUser, ",", err)
		}

		if sessionUser != nil && sessionUser.IsValid() {
			r = r.WithContext(frameworksecurity.AddUserToContext(r.Context(), prepareConsoleUIUser(sessionUser)))
		}

		if !options.OptionLogin {
			if err != nil || sessionUser == nil || !sessionUser.IsValid() {
				o := api.PrepareErrorJson("invalid login", http.StatusUnauthorized)
				f.WriteJSON(w, o, http.StatusUnauthorized)
				return
			}
		}

		next(w, r, ps)
	}
}

var getConsoleUIUserPermissions = frameworksecurity.GetUserPermissions

func prepareConsoleUIUser(sessionUser *frameworksecurity.UserSessionInfo) *frameworksecurity.UserSessionInfo {
	if sessionUser == nil {
		return nil
	}

	cloned := *sessionUser
	cloned.Roles = append([]string(nil), sessionUser.Roles...)
	if sessionUser.UserAssignedPermission != nil {
		cloned.UserAssignedPermission = frameworksecurity.NewUserAssignedPermission(sessionUser.UserAssignedPermission.GetPermissionKeys(), nil)
	}
	if hasConsoleAdminRole(cloned.Roles) {
		cloned.UserAssignedPermission = frameworksecurity.NewUserAssignedPermission(frameworksecurity.GetAllPermissionKeys(), nil)
	} else {
		cloned.UserAssignedPermission = getConsoleUIUserPermissions(&cloned)
	}

	// GetUserPermissions may return a cached permission set and replace the
	// permissions copied from the Console token. Add Console's framework-level
	// defaults only after that resolution so license info remains accessible.
	consolesecurity.EnsureFrameworkDefaultPermissions(&cloned)
	return &cloned
}

func hasConsoleAdminRole(roles []string) bool {
	for _, role := range roles {
		if role == consolesecurity.RoleAdminName || role == frameworksecurity.RoleAdmin {
			return true
		}
	}
	return false
}
