package filter

import (
	"testing"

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
