package filter

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	api2 "infini.sh/framework/core/api"
	httprouter "infini.sh/framework/core/api/router"
	"infini.sh/framework/core/config"
	"infini.sh/framework/core/global"

	consolesecurity "infini.sh/console/core/security"
	frameworksecurity "infini.sh/framework/core/security"
	_ "infini.sh/framework/core/security/filters"
)

func TestPrepareConsoleUIUserKeepsDefaultLicensePermissionAfterRoleResolution(t *testing.T) {
	original := getConsoleUIUserPermissions
	getConsoleUIUserPermissions = func(_ *frameworksecurity.UserSessionInfo) *frameworksecurity.UserAssignedPermission {
		// Simulate a cached role permission set that does not contain the
		// Console's framework-level license permission.
		return frameworksecurity.NewUserAssignedPermission([]frameworksecurity.PermissionKey{
			frameworksecurity.GetSimplePermission("cluster", "unit", "read"),
		}, nil)
	}
	defer func() { getConsoleUIUserPermissions = original }()

	user := prepareConsoleUIUser(&frameworksecurity.UserSessionInfo{
		Roles: []string{"Readonly"},
	})
	if user == nil || user.UserAssignedPermission == nil {
		t.Fatal("expected resolved Console UI permissions")
	}

	want := frameworksecurity.GetSimplePermission("generic", "license", "info")
	for _, got := range user.UserAssignedPermission.GetPermissionKeys() {
		if got == want {
			return
		}
	}
	t.Fatalf("expected default license info permission %q after role resolution, got %v", want, user.UserAssignedPermission.GetPermissionKeys())
}

func TestConsoleAuthFilterRunsAfterFrameworkAuthFilter(t *testing.T) {
	if got, want := (&AuthFilter{}).GetPriority(), 201; got != want {
		t.Fatalf("expected Console auth filter priority %d to run after Framework auth filter priority 200, got %d", want, got)
	}
}

func TestPrepareConsoleUIUserGrantsLicenseInfoToAdministrator(t *testing.T) {
	licenseInfo := frameworksecurity.GetOrInitPermission("generic", "license", "info")
	user := &frameworksecurity.UserSessionInfo{
		Provider: frameworksecurity.DefaultNativeAuthBackend,
		Login:    "admin",
		Roles:    []string{consolesecurity.RoleAdminName},
	}

	enriched := prepareConsoleUIUser(user)
	if enriched == nil || enriched.UserAssignedPermission == nil {
		t.Fatal("expected Console Administrator to receive a resolved permission set")
	}
	if !hasFrameworkAdminRole(enriched.Roles) {
		t.Fatalf("expected Console Administrator to map to Framework admin role, got %v", enriched.Roles)
	}
	permissionID := frameworksecurity.MustRegisterPermissionByKeys([]frameworksecurity.PermissionKey{licenseInfo})[0]
	if !enriched.UserAssignedPermission.ValidateFor(permissionID) {
		t.Fatalf("expected Console Administrator to have license info permission, got %v", enriched.UserAssignedPermission.GetPermissionKeys())
	}
}

func TestConsoleUIPermissionFilterAllowsAdministratorAndRejectsReadonly(t *testing.T) {
	originalAuthEnabled := global.Env().SystemConfig.WebAppConfig.Security.Enabled
	global.Env().SystemConfig.WebAppConfig.Security.Enabled = true
	t.Cleanup(func() {
		global.Env().SystemConfig.WebAppConfig.Security.Enabled = originalAuthEnabled
	})

	originalPermissionsResolver := getConsoleUIUserPermissions
	getConsoleUIUserPermissions = func(_ *frameworksecurity.UserSessionInfo) *frameworksecurity.UserAssignedPermission {
		return frameworksecurity.NewUserAssignedPermission([]frameworksecurity.PermissionKey{}, nil)
	}
	t.Cleanup(func() { getConsoleUIUserPermissions = originalPermissionsResolver })

	frameworksecurity.RegisterHTTPAuthFilterProviderWithPriority("console-ui-permission-filter-test", func(_ http.ResponseWriter, req *http.Request) (*frameworksecurity.UserClaims, error) {
		switch req.Header.Get("Authorization") {
		case "Bearer console-ui-admin":
			claims := frameworksecurity.NewUserClaims()
			claims.UserSessionInfo = &frameworksecurity.UserSessionInfo{
				Provider: frameworksecurity.DefaultNativeAuthBackend,
				Login:    "admin",
				UserID:   "console-ui-admin-test",
				Roles:    []string{consolesecurity.RoleAdminName},
			}
			return claims, nil
		case "Bearer console-ui-readonly":
			claims := frameworksecurity.NewUserClaims()
			claims.UserSessionInfo = &frameworksecurity.UserSessionInfo{
				Provider: frameworksecurity.DefaultNativeAuthBackend,
				Login:    "readonly",
				UserID:   "console-ui-readonly-test",
				Roles:    []string{"Readonly"},
			}
			return claims, nil
		default:
			return nil, nil
		}
	}, 1)

	permission := frameworksecurity.GetOrInitPermission("generic", "console_ui_filter_test", "read")
	const route = "/__test/console-ui-permission-filter"
	api2.HandleUIMethod(api2.GET, route, func(w http.ResponseWriter, _ *http.Request, _ httprouter.Params) {
		w.WriteHeader(http.StatusOK)
	}, api2.RequireLogin(), api2.RequirePermission(permission))

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve test web binding: %v", err)
	}
	binding := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("release test web binding: %v", err)
	}

	webCfg := config.WebAppConfig{}
	webCfg.NetworkConfig.Binding = binding
	api2.StartWeb(webCfg)
	defer api2.StopWeb(webCfg)

	for _, tc := range []struct {
		name       string
		token      string
		wantStatus int
	}{
		{name: "administrator bypass", token: "Bearer console-ui-admin", wantStatus: http.StatusOK},
		{name: "readonly denied", token: "Bearer console-ui-readonly", wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, route, nil)
			req.Header.Set("Authorization", tc.token)
			resp := httptest.NewRecorder()
			if err := api2.ServeRegisteredUIRequest(resp, req); err != nil {
				t.Fatalf("serve registered UI request: %v", err)
			}
			if resp.Code != tc.wantStatus {
				t.Fatalf("expected HTTP %d, got %d: %s", tc.wantStatus, resp.Code, resp.Body.String())
			}
		})
	}
}

func TestConsoleAuthFilterReusesFrameworkAuthenticatedContext(t *testing.T) {
	originalAuthEnabled := global.Env().SystemConfig.WebAppConfig.Security.Enabled
	global.Env().SystemConfig.WebAppConfig.Security.Enabled = true
	t.Cleanup(func() {
		global.Env().SystemConfig.WebAppConfig.Security.Enabled = originalAuthEnabled
	})

	sessionUser := &frameworksecurity.UserSessionInfo{
		Provider: frameworksecurity.DefaultNativeAuthBackend,
		Login:    "admin",
		UserID:   "context-admin",
		Roles:    []string{consolesecurity.RoleAdminName},
	}
	req := httptest.NewRequest(http.MethodGet, "/_license/info", nil)
	req = req.WithContext(frameworksecurity.AddUserToContext(req.Context(), sessionUser))
	resp := httptest.NewRecorder()

	options := &api2.HandlerOptions{}
	api2.RequireLogin()(options)
	api2.RequirePermission(frameworksecurity.GetOrInitPermission("generic", "license", "info"))(options)

	called := false
	handler := (&AuthFilter{}).ApplyFilter(http.MethodGet, "/_license/info", options,
		func(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
			called = true
			user, err := frameworksecurity.GetUserFromRequest(r)
			if err != nil {
				t.Errorf("get enriched user from request context: %v", err)
				return
			}
			if !hasFrameworkAdminRole(user.Roles) {
				t.Errorf("expected Console Administrator to be mapped to Framework admin, got %v", user.Roles)
			}
		})
	handler(resp, req, nil)

	if !called {
		t.Fatalf("expected Console auth filter to continue using the Framework-authenticated context user, got HTTP %d: %s", resp.Code, resp.Body.String())
	}
}
