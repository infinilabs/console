package filter

import (
	"testing"

	consolesecurity "infini.sh/console/core/security"
	frameworksecurity "infini.sh/framework/core/security"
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
