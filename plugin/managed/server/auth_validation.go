package server

import (
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"

	log "github.com/cihub/seelog"
	agent_common "infini.sh/console/modules/agent/common"
	"infini.sh/framework/core/global"
	"infini.sh/framework/core/model"
	"infini.sh/framework/core/util"
	configcommon "infini.sh/framework/modules/configs/common"
)

const legacyManagedAuthMaxVersion = agent_common.LegacyAgentMaxVersion

func validateManagedAgentRequestAuth(req *http.Request, instance *model.Instance) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Errorf("panic while validating managed Gateway registration auth: %v\n%s", recovered, debug.Stack())
			err = fmt.Errorf("failed to validate managed Gateway registration credentials")
		}
	}()
	if instance == nil {
		return fmt.Errorf("managed instance is nil")
	}
	var fallbackBasicAuth *model.BasicAuth
	if environment := global.Env(); environment != nil {
		fallbackBasicAuth = (*model.BasicAuth)(&environment.SystemConfig.Configs.ManagerConfig.BasicAuth)
	}
	return agent_common.ValidateManagerRequestAuth(req, instance, fallbackBasicAuth)
}

func validateLegacyCompatibleManagedAgentRequestAuth(req *http.Request, instance *model.Instance) error {
	version := ""
	if instance != nil {
		version = instance.Application.Version.VersionNumber
	}
	return validateLegacyCompatibleManagedAgentRequestAuthForVersion(req, instance, version)
}

func validateLegacyCompatibleManagedAgentRequestAuthForVersion(req *http.Request, instance *model.Instance, version string) error {
	if shouldAllowLegacyManagedRequestWithoutAuthVersion(req, version) {
		return nil
	}
	return validateManagedAgentRequestAuth(req, instance)
}

func isLegacyManagedRegisterRequest(req *http.Request, client *model.Instance, accessToken *configcommon.RegisterToken) bool {
	if client == nil {
		return false
	}
	if !shouldAllowLegacyManagedRequestWithoutAuth(req, client) {
		return false
	}
	return true
}

func isLegacyManagedBasicAuthRequest(req *http.Request, instance *model.Instance) bool {
	if instance == nil {
		return false
	}
	if !isLegacyManagedVersion(instance.Application.Version.VersionNumber) {
		return false
	}
	managerAuth := global.Env().SystemConfig.Configs.ManagerConfig.BasicAuth
	if req == nil || agent_common.ExtractManagerToken(req) != "" || strings.TrimSpace(managerAuth.Username) == "" {
		return false
	}
	user, password, ok := req.BasicAuth()
	if !ok {
		return false
	}
	return user == managerAuth.Username && password == managerAuth.Password.Get()
}

func shouldAllowLegacyManagedRequestWithoutAuth(req *http.Request, instance *model.Instance) bool {
	if instance == nil {
		return false
	}
	return shouldAllowLegacyManagedRequestWithoutAuthVersion(req, instance.Application.Version.VersionNumber)
}

func shouldAllowLegacyManagedRequestWithoutAuthVersion(req *http.Request, version string) bool {
	return isLegacyManagedVersion(version)
}

func isLegacyManagedVersion(version string) bool {
	version = strings.TrimSpace(version)
	if version == "" {
		return false
	}
	parsed, err := util.ParseSemantic(version)
	if err != nil {
		parsed, err = util.ParseGeneric(version)
		if err != nil {
			return false
		}
	}
	cmp, err := parsed.Compare(legacyManagedAuthMaxVersion)
	if err != nil {
		return false
	}
	return cmp <= 0
}
