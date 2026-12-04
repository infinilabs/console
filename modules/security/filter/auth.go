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
	// Framework's AuthFilter runs at priority 200. The filter chain is wrapped
	// in descending priority order, so this higher priority makes Framework
	// authentication run first and Console permission enrichment run second.
	// Keeping these priorities distinct avoids nondeterministic ordering from
	// sort.Slice when both filters previously used 200.
	return 201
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
		// Framework's AuthFilter has already authenticated the request and
		// attached the resolved session to its context. Reuse that identity
		// so permission enrichment operates on the exact user authenticated
		// by the preceding Framework filter.
		sessionUser, err := consoleUIUserFromRequest(w, r)

		if global.Env().IsDebug {
			log.Debug(method, ",", pattern, ",", sessionUser, ",", err)
		}

		if sessionUser != nil && sessionUser.IsValid() {
			consoleUser := prepareConsoleUIUser(sessionUser)
			if global.Env().IsDebug && consoleUser != nil {
				permissionCount := 0
				if consoleUser.UserAssignedPermission != nil {
					permissionCount = len(consoleUser.UserAssignedPermission.GetPermissionKeys())
				}
				log.Debug("console UI auth enriched: method=", method,
					", route=", pattern,
					", user_id=", consoleUser.UserID,
					", provider=", consoleUser.Provider,
					", login=", consoleUser.Login,
					", roles=", consoleUser.Roles,
					", permission_count=", permissionCount,
					", administrator=", hasConsoleAdminRole(consoleUser.Roles))
			}
			r = r.WithContext(frameworksecurity.AddUserToContext(r.Context(), consoleUser))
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

func consoleUIUserFromRequest(w http.ResponseWriter, req *http.Request) (*frameworksecurity.UserSessionInfo, error) {
	if req != nil {
		if sessionUser, err := frameworksecurity.GetUserFromRequest(req); err == nil && sessionUser != nil && sessionUser.IsValid() {
			return sessionUser, nil
		}
	}
	return frameworksecurity.ValidateLogin(w, req)
}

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
		// Console's built-in superuser role is named "Administrator", while
		// Framework's PermissionFilter only recognizes the role "admin" for
		// its administrator bypass. Normalize the role on this request-local
		// copy so Console administrators are treated consistently by every
		// Framework UI permission check.
		if !hasFrameworkAdminRole(cloned.Roles) {
			cloned.Roles = append(cloned.Roles, frameworksecurity.RoleAdmin)
		}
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

func hasFrameworkAdminRole(roles []string) bool {
	for _, role := range roles {
		if role == frameworksecurity.RoleAdmin {
			return true
		}
	}
	return false
}

func hasConsoleAdminRole(roles []string) bool {
	for _, role := range roles {
		if role == consolesecurity.RoleAdminName || role == frameworksecurity.RoleAdmin {
			return true
		}
	}
	return false
}
