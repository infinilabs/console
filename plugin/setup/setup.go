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

package task

import (
	"bufio"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	uri2 "net/url"
	"path"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	console_common "infini.sh/console/common"
	core2 "infini.sh/console/core"
	"infini.sh/console/core/security"
	"infini.sh/framework/lib/go-ucfg"
	elastic2 "infini.sh/framework/modules/elastic"

	log "github.com/cihub/seelog"
	elastic3 "infini.sh/console/modules/elastic/api"
	security2 "infini.sh/console/modules/security"
	"infini.sh/framework/core/api"
	httprouter "infini.sh/framework/core/api/router"
	"infini.sh/framework/core/credential"
	"infini.sh/framework/core/elastic"
	"infini.sh/framework/core/env"
	"infini.sh/framework/core/errors"
	"infini.sh/framework/core/global"
	"infini.sh/framework/core/keystore"
	"infini.sh/framework/core/kv"
	"infini.sh/framework/core/model"
	"infini.sh/framework/core/module"
	"infini.sh/framework/core/orm"
	"infini.sh/framework/core/pipeline"
	frameworksecurity "infini.sh/framework/core/security"
	"infini.sh/framework/core/util"
	"infini.sh/framework/lib/fasthttp"
	"infini.sh/framework/lib/fasttemplate"
	keystore2 "infini.sh/framework/lib/keystore"
	elastic1 "infini.sh/framework/modules/elastic/common"
	frameworkrbac "infini.sh/framework/modules/security/native"
	"infini.sh/framework/plugins/replay"
)

// Easysearch auto create ingest user password
const ingestUser = "infini-ingest"
const systemClusterIngestPasswordKey = "SYSTEM_CLUSTER_INGEST_PASSWORD"

type Module struct {
	api.Handler
}

func (module *Module) Name() string {
	return "setup"
}

func init() {
	module.RegisterSystemModule(&Module{})
}

func (module *Module) Setup() {
	registerPublicSetupRoute := func(method api.Method, path string, handler func(w http.ResponseWriter, req *http.Request, ps httprouter.Params)) {
		api.HandleUIMethod(method, path,
			handler,
			api.AllowPublicAccess())
	}

	registerPublicSetupRoute(api.POST, "/account/replay_nonce", core2.RequireSecureTransport(frameworkrbac.IssueReplayNonce))
	registerPublicSetupRoute(api.POST, "/setup/_validate", core2.RequireSecureTransport(core2.RequireReplayProtection(module.validate)))
	registerPublicSetupRoute(api.POST, "/setup/_initialize", core2.RequireSecureTransport(core2.RequireReplayProtection(module.initialize)))
	registerPublicSetupRoute(api.POST, "/setup/_validate_secret", core2.RequireSecureTransport(core2.RequireReplayProtection(module.validateSecret)))
	registerPublicSetupRoute(api.POST, "/setup/_initialize_template", core2.RequireSecureTransport(core2.RequireReplayProtection(module.initializeTemplate)))
	elastic3.RegisterPublicUITestAPI()

	api.HandleAPIMethod(api.POST, "/account/replay_nonce", core2.RequireSecureTransport(frameworkrbac.IssueReplayNonce))
	api.HandleAPIMethod(api.POST, "/setup/_validate", core2.RequireSecureTransport(core2.RequireReplayProtection(module.validate)))
	api.HandleAPIMethod(api.POST, "/setup/_initialize", core2.RequireSecureTransport(core2.RequireReplayProtection(module.initialize)))
	api.HandleAPIMethod(api.POST, "/setup/_validate_secret", core2.RequireSecureTransport(core2.RequireReplayProtection(module.validateSecret)))
	api.HandleAPIMethod(api.POST, "/setup/_initialize_template", core2.RequireSecureTransport(core2.RequireReplayProtection(module.initializeTemplate)))
	elastic3.InitTestAPI()
}

var setupFinishedCallback = []func(){}
var setupCallbackOnce sync.Once
var setupInitializeRunning uint32
var consoleReady uint32

// Capture the beginning of the first-run setup process, not the final initialize request.
// Credentials created while the setup wizard is running must survive a secret migration.
var setupCredentialInvalidationCutoff = time.Now()
var completedSystemTemplates = struct {
	sync.Mutex
	names map[string]bool
}{names: make(map[string]bool)}

func markSystemTemplateInitialized(name string) bool {
	completedSystemTemplates.Lock()
	defer completedSystemTemplates.Unlock()
	completedSystemTemplates.names[name] = true
	for _, required := range []string{"template_ilm", "insight", "alerting", "agent", "view"} {
		if !completedSystemTemplates.names[required] {
			return false
		}
	}
	return true
}

func areSystemTemplatesInitialized() bool {
	completedSystemTemplates.Lock()
	defer completedSystemTemplates.Unlock()
	for _, required := range []string{"template_ilm", "insight", "alerting", "agent", "view"} {
		if !completedSystemTemplates.names[required] {
			return false
		}
	}
	return true
}

// IsConsoleReady reports whether Console has completed the initialization required by managed Gateway registration.
func IsConsoleReady() bool {
	return atomic.LoadUint32(&consoleReady) == 1
}

// MarkConsoleReady marks Console ready only after its startup/template initialization has completed.
func MarkConsoleReady() {
	atomic.StoreUint32(&consoleReady, 1)
}

func RegisterSetupCallback(f func()) {
	setupFinishedCallback = append(setupFinishedCallback, f)
}

func InvokeSetupCallback() {
	setupCallbackOnce.Do(func() {
		for _, v := range setupFinishedCallback {
			v()
		}
	})
}

func InvokeSetupCallbackAsync(before func() error, after func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Errorf("setup callback panic: %v", r)
			}
		}()
		if before != nil {
			if err := before(); err != nil {
				log.Errorf("setup credential migration failed: %v", err)
				return
			}
		}
		InvokeSetupCallback()
		if after != nil {
			after()
		}
	}()
}

func getOrCreateIngestPassword() (string, error) {
	value, err := keystore.GetValue(systemClusterIngestPasswordKey)
	if err == nil && len(value) > 0 {
		return string(value), nil
	}
	if err != nil && err != keystore2.ErrKeyDoesntExists {
		return "", err
	}

	password := util.GenerateSecureString(20)
	if err := keystore.SetValue(systemClusterIngestPasswordKey, []byte(password)); err != nil {
		return "", err
	}
	return password, nil
}

func acquireSetupInitialization() bool {
	return atomic.CompareAndSwapUint32(&setupInitializeRunning, 0, 1)
}

func releaseSetupInitialization() {
	atomic.StoreUint32(&setupInitializeRunning, 0)
}

func EnsureSystemClusterBasicAuth() error {
	sysClusterID, ok := lookupSystemClusterID()
	if !ok {
		return nil
	}
	conf := elastic.GetConfigNoPanic(sysClusterID)
	if conf == nil || (conf.BasicAuth != nil && conf.BasicAuth.Username != "") || conf.CredentialID == "" {
		return nil
	}

	basicAuth, err := elastic1.GetBasicAuth(conf)
	if err != nil {
		return err
	}
	if basicAuth == nil {
		return nil
	}

	conf.BasicAuth = basicAuth
	if meta := elastic.GetMetadata(sysClusterID); meta != nil && meta.Config != nil {
		meta.Config.BasicAuth = basicAuth
	}
	elastic.UpdateConfig(*conf)
	return nil
}

func ResolveManagedAgentTemplateCredentials(client elastic.API, indexPrefix string) (string, string, error) {
	if client == nil {
		return "", "", fmt.Errorf("system cluster client not found")
	}
	version := client.GetVersion()
	distribution := version.Distribution
	if distribution == "" {
		distribution = elastic.Elasticsearch
	}
	if distribution == elastic.Easysearch {
		agentPassword, err := getOrCreateIngestPassword()
		if err != nil {
			return "", "", err
		}
		if _, err := client.GetPrivileges(); err != nil {
			return "", "", err
		}
		if err := initIngestUser(client, indexPrefix, ingestUser, agentPassword); err != nil {
			return "", "", err
		}
		return ingestUser, systemClusterIngestPasswordKey, nil
	}
	if err := EnsureSystemClusterBasicAuth(); err != nil {
		return "", "", err
	}
	sysClusterID, ok := lookupSystemClusterID()
	if !ok {
		return "", "SYSTEM_CLUSTER_PASS", nil
	}
	cfg := elastic.GetConfigNoPanic(sysClusterID)
	if cfg != nil && cfg.BasicAuth != nil {
		return cfg.BasicAuth.Username, "SYSTEM_CLUSTER_PASS", nil
	}
	return "", "SYSTEM_CLUSTER_PASS", nil
}

func lookupSystemClusterID() (string, bool) {
	value := global.Lookup(elastic.GlobalSystemElasticsearchID)
	sysClusterID, ok := value.(string)
	if !ok || sysClusterID == "" {
		return "", false
	}
	return sysClusterID, true
}

// Start initializes the module and registers a change event for credentials.
func (module *Module) Start() error {
	if !global.Env().SetupRequired() {
		if err := EnsureSystemClusterBasicAuth(); err != nil {
			log.Error(err)
		}
	}
	credential.RegisterChangeEvent(func(cred *credential.Credential) {
		if cred == nil {
			return
		}
		sysClusterID, ok := lookupSystemClusterID()
		if !ok {
			return
		}
		conf := elastic.GetConfig(sysClusterID)
		if conf == nil {
			return
		}
		if conf.CredentialID != cred.ID {
			return
		}
		bv, err := cred.Decode()
		if err != nil {
			log.Error(err)
			return
		}
		if basicAuth, ok := bv.(model.BasicAuth); ok {
			err = keystore.SetValue("SYSTEM_CLUSTER_PASS", []byte(basicAuth.Password.Get()))
			if err != nil {
				log.Error(err)
			}
			conf.BasicAuth = &basicAuth
			if meta := elastic.GetMetadata(sysClusterID); meta != nil && meta.Config != nil {
				meta.Config.BasicAuth = &basicAuth
			}
			elastic.UpdateConfig(*conf)
		}
	})
	return nil
}

// Stop is a no-op for this module, as it does not require any specific shutdown logic.
func (module *Module) Stop() error {
	return nil
}

// SetupRequest represents the request structure for setting up the Elasticsearch cluster.
type SetupRequest struct {
	Cluster struct {
		Host     string   `json:"host"`
		Schema   string   `json:"schema"`
		Endpoint string   `json:"endpoint"`
		Username string   `json:"username"`
		Password string   `json:"password"`
		Hosts    []string `json:"hosts"`
	} `json:"cluster"`

	Skip               bool   `json:"skip"`
	ResetUser          bool   `json:"reset_user"`
	BootstrapUsername  string `json:"bootstrap_username"`
	BootstrapPassword  string `json:"bootstrap_password"`
	CredentialSecret   string `json:"credential_secret"`
	InitializeTemplate string `json:"initialize_template"`
	Language           string `json:"language,omitempty"`
	PrimaryShards      int    `json:"primary_shards"`
	AutoExpandReplicas string `json:"auto_expand_replicas"`
	EnableRollup       bool   `json:"enable_rollup"`
}

var GlobalSystemElasticsearchID = "infini_default_system_cluster"

const IndicesExists = "elasticsearch_indices_exists"
const TemplateExists = "elasticsearch_template_exists"
const VersionNotSupport = "unknown_cluster_version"

var cfg1 elastic1.ORMConfig

const defaultSetupAutoExpandReplicas = "0-1"

var setupAutoExpandReplicasPattern = regexp.MustCompile(`^(false|all|\d+-\d+)$`)

func (r *SetupRequest) shouldResetBootstrapUser() bool {
	if !r.Skip {
		return true
	}
	return r.ResetUser
}

func validateSetupBootstrap(request *SetupRequest) error {
	request.BootstrapUsername = strings.TrimSpace(request.BootstrapUsername)
	if !request.shouldResetBootstrapUser() {
		request.BootstrapUsername = ""
		request.BootstrapPassword = ""
		return nil
	}
	if request.BootstrapUsername == "" {
		return fmt.Errorf("bootstrap username is required when resetting administrator")
	}
	if strings.TrimSpace(request.BootstrapPassword) == "" {
		return fmt.Errorf("bootstrap password is required when resetting administrator")
	}
	if !util.ValidateSecure(request.BootstrapPassword) {
		return fmt.Errorf("bootstrap password does not meet security requirements")
	}
	return nil
}

func upsertBootstrapUser(username, password string) error {
	existingUser, err := findBootstrapUserByUsername(username)
	if err != nil {
		return err
	}

	user, isNewUser, err := buildBootstrapUser(existingUser, username, password)
	if err != nil {
		return err
	}

	if isNewUser {
		return orm.Save(orm.NewContext(), user)
	}

	if err := orm.Update(orm.NewContext(), user); err != nil {
		return err
	}
	security.DeleteUserToken(user.ID)
	return nil
}

func findBootstrapUserByUsername(username string) (*security.User, error) {
	user := &security.User{}
	err, result := orm.GetBy("name", username, user)
	if err != nil {
		return nil, err
	}
	if len(result.Result) == 0 {
		return nil, nil
	}

	buf := util.MustToJSONBytes(result.Result[0])
	util.MustFromJSONBytes(buf, user)
	return user, nil
}

func buildBootstrapUser(existingUser *security.User, username, password string) (*security.User, bool, error) {
	material, err := frameworksecurity.GeneratePasswordMaterial(password)
	if err != nil {
		return nil, false, err
	}

	enabled := true
	now := time.Now()
	adminRole := security.UserRole{
		ID:   security.RoleAdminName,
		Name: security.RoleAdminName,
	}

	if existingUser != nil && existingUser.ID != "" {
		user := *existingUser
		user.Username = username
		user.Nickname = username
		user.Password = material.Hash
		user.PasswordSalt = material.Salt
		user.PasswordVerifier = material.Verifier
		user.Enabled = &enabled
		if !hasUserRole(user.Roles, adminRole.Name) {
			user.Roles = append(user.Roles, adminRole)
		}
		user.Updated = &now
		return &user, false, nil
	}

	user := &security.User{}
	user.ID = "default_user_" + username
	user.Username = username
	user.Nickname = username
	user.Password = material.Hash
	user.PasswordSalt = material.Salt
	user.PasswordVerifier = material.Verifier
	user.Enabled = &enabled
	user.Roles = []security.UserRole{adminRole}
	user.Created = &now
	user.Updated = &now
	return user, true, nil
}

func hasUserRole(roles []security.UserRole, roleName string) bool {
	for _, role := range roles {
		if role.Name == roleName {
			return true
		}
	}
	return false
}

func resolveSetupTemplateSettings(client elastic.API, request *SetupRequest) (int, string, error) {
	primaryShards := request.PrimaryShards
	if primaryShards <= 0 {
		health, err := client.ClusterHealth(context.Background())
		if err != nil {
			return 0, "", err
		}
		if health != nil {
			if health.NumberOf_data_nodes > 0 {
				primaryShards = health.NumberOf_data_nodes
			} else if health.NumberOfNodes > 0 {
				primaryShards = health.NumberOfNodes
			}
		}
	}
	if primaryShards <= 0 {
		primaryShards = 1
	}

	autoExpandReplicas := strings.TrimSpace(request.AutoExpandReplicas)
	if autoExpandReplicas == "" {
		autoExpandReplicas = defaultSetupAutoExpandReplicas
	}
	if !setupAutoExpandReplicasPattern.MatchString(autoExpandReplicas) {
		return 0, "", errors.Errorf("invalid auto expand replicas, expected false, all, or a range like 0-1")
	}

	return primaryShards, autoExpandReplicas, nil
}

func ResolveRelayPartitionSize(client elastic.API) int {
	if client == nil {
		return 1
	}

	health, err := client.ClusterHealth(context.Background())
	if err != nil || health == nil {
		return 1
	}
	if health.NumberOf_data_nodes > 0 {
		return health.NumberOf_data_nodes
	}
	if health.NumberOfNodes > 0 {
		return health.NumberOfNodes
	}
	return 1
}

// validate checks the Elasticsearch cluster configuration and validates the setup.
func (module *Module) validate(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {

	if !global.Env().SetupRequired() {
		module.WriteError(w, "setup not permitted", http.StatusInternalServerError)
		return
	}

	request := &SetupRequest{}
	err := module.DecodeJSON(r, request)
	if err != nil {
		module.WriteError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	success := false
	var errType string
	var fixTips string
	var code = http.StatusOK
	defer func() {

		global.Env().CheckSetup()

		result := util.MapStr{}
		result["success"] = success

		if !global.Env().IsDebug {
			if r := recover(); r != nil {
				var v string
				switch r.(type) {
				case error:
					v = r.(error).Error()
				case runtime.Error:
					v = r.(runtime.Error).Error()
				case string:
					v = r.(string)
				}
				if v != "" {
					success = false
					result["error"] = util.MapStr{
						"reason": v,
					}
					if errType != "" {
						result["type"] = errType
					}
					if fixTips != "" {
						result["fix_tips"] = fixTips
					}
					code = http.StatusInternalServerError
				}
			}
		}
		module.WriteJSON(w, result, code)
	}()

	err, client := module.initTempClient(request)
	if err != nil {
		panic(err)
	}

	//validate version
	verInfo, err := console_common.ClusterVersion(elastic.GetMetadata(cfg.ID))
	if err != nil {
		panic(err)
	}
	if verInfo.Version.Distribution != elastic.Easysearch {
		log.Warnf("non-recommended search engine distribution detected: '%v'. For optimal performance and full feature support, it is highly recommended to use Easysearch.", verInfo.Version.Distribution)
	}
	cfg1 = elastic1.ORMConfig{}
	exist, err := env.ParseConfig("elastic.orm", &cfg1)
	if exist && err != nil && global.Env().SystemConfig.Configs.PanicOnConfigError {
		panic(err)
	}

	if cfg1.IndexPrefix == "" {
		cfg1.IndexPrefix = ".infini_"
	}
	if cfg1.TemplateName == "" {
		cfg1.TemplateName = ".infini"
	}

	//validate indices
	indices, err := client.GetIndices(util.TrimSpaces(cfg1.IndexPrefix) + "*")
	if err != nil {
		panic(err)
	}

	if indices != nil && len(*indices) > 0 {
		buff := bytes.Buffer{}
		tipBuff := bytes.Buffer{}
		for k, _ := range *indices {
			buff.WriteString(k)
			buff.WriteString("\n")

			tipBuff.WriteString("DELETE ")
			tipBuff.WriteString(k)
			tipBuff.WriteString("\n")
		}
		errType = IndicesExists
		fixTips = tipBuff.String()
		panic(errors.Errorf("there are following indices exists in target elasticsearch: \n%v", buff.String()))
	}

	ok, err := client.TemplateExists(cfg1.TemplateName)
	if err != nil {
		panic(err)
	}
	if ok {
		errType = TemplateExists
		fixTips = "DELETE /_template/" + util.TrimSpaces(cfg1.TemplateName)
		panic(errors.Errorf("there are following template already exists in target elasticsearch: \n%v", cfg1.TemplateName))
	}

	success = true
	module.registerORM(client)
}

var cfg elastic.ElasticsearchConfig

// initTempClient initializes a temporary Elasticsearch client based on the provided setup request.
func (module *Module) initTempClient(request *SetupRequest) (error, elastic.API) {
	if request.Cluster.Endpoint == "" && request.Cluster.Host == "" {
		panic("invalid configuration")
	}

	if request.Cluster.Endpoint == "" {
		if request.Cluster.Host != "" && request.Cluster.Schema != "" {
			request.Cluster.Endpoint = fmt.Sprintf("%v://%v", request.Cluster.Schema, request.Cluster.Host)
		}
	}

	cfg = elastic.ElasticsearchConfig{
		Enabled:  true,
		Reserved: true,
		Endpoint: request.Cluster.Endpoint,
		BasicAuth: &model.BasicAuth{
			Username: request.Cluster.Username,
			Password: ucfg.SecretString(request.Cluster.Password),
		},
		Hosts: request.Cluster.Hosts,
	}

	if cfg.Endpoint != "" && cfg.Host == "" {
		uri, err := uri2.Parse(cfg.Endpoint)
		if err != nil {
			panic(err)
		}
		cfg.Host = uri.Host
		cfg.Schema = uri.Scheme
	}

	cfg.ID = GlobalSystemElasticsearchID
	cfg.Name = "INFINI_SYSTEM (" + util.PickRandomName() + ")"
	elastic.InitMetadata(&cfg, true)
	verInfo, err := console_common.ClusterVersion(elastic.GetMetadata(cfg.ID))
	if err != nil {
		panic(err)
	}
	cfg.ClusterUUID = verInfo.ClusterUUID

	client, err := elastic1.InitClientWithConfig(cfg)
	if err != nil {
		return err, nil
	}

	global.Register(elastic.GlobalSystemElasticsearchID, GlobalSystemElasticsearchID)

	elastic.UpdateConfig(cfg)
	elastic.UpdateClient(cfg, client)
	health, err := client.ClusterHealth(context.Background())
	if err != nil {
		return err, nil
	}
	if health != nil {
		if health.Status == "red" {
			return errors.Errorf("cluster health status is red, please fix the cluster before setup"), nil
		}
		cfg.RawName = health.Name
	}
	ver := client.GetVersion()
	cfg.Version = ver.Number
	cfg.Distribution = ver.Distribution

	return err, client
}

// initialize sets up the Elasticsearch cluster with the provided configuration and initializes the system.
func (module *Module) registerORM(client elastic.API) {
	if cfg1.IndexPrefix == "" {
		cfg1.IndexPrefix = ".infini_"
	}
	if cfg1.TemplateName == "" {
		cfg1.TemplateName = ".infini"
	}

	if !cfg1.Enabled {
		cfg1.Enabled = true
	}

	if !cfg1.InitTemplate {
		cfg1.InitTemplate = true
	}

	cfg.Reserved = true
	cfg.Monitored = true
	cfg.Source = elastic.ElasticsearchConfigSourceElasticsearch

	//处理ORM
	handler := elastic2.ElasticORM{Client: client, Config: cfg1}

	orm.Register("elastic_setup_"+util.GetUUID(), &handler)
}

func (module *Module) initialize(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	if !global.Env().SetupRequired() {
		module.WriteError(w, "setup not permitted", http.StatusInternalServerError)
		return
	}
	if !acquireSetupInitialization() {
		module.WriteError(w, "setup is already running", http.StatusConflict)
		return
	}
	defer releaseSetupInitialization()
	// Capture the cutoff before setup starts. Credentials created while setup is
	// running (for example, Gateway bootstrap tokens) must not be invalidated by
	// the legacy-secret migration that runs asynchronously at the end.
	credentialInvalidationCutoff := setupCredentialInvalidationCutoff
	atomic.StoreUint32(&consoleReady, 0)
	request := &SetupRequest{}
	err := module.DecodeJSON(r, request)
	if err != nil {
		module.WriteError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := validateSetupBootstrap(request); err != nil {
		module.WriteError(w, err.Error(), http.StatusBadRequest)
		return
	}

	var (
		success        = false
		errType        string
		fixTips        string
		code           = http.StatusOK
		secretMismatch = false
	)
	defer func() {

		global.Env().CheckSetup()

		result := util.MapStr{
			"secret_mismatch": secretMismatch,
		}
		result["success"] = success
		if !global.Env().IsDebug {
			if r := recover(); r != nil {
				var v string
				switch r.(type) {
				case error:
					v = r.(error).Error()
				case runtime.Error:
					v = r.(runtime.Error).Error()
				case string:
					v = r.(string)
				}
				if v != "" {
					success = false
					result["error"] = util.MapStr{
						"reason": v,
					}
					if errType != "" {
						result["type"] = errType
					}
					if fixTips != "" {
						result["fix_tips"] = fixTips
					}
					code = http.StatusInternalServerError
				}
			}
		}

		module.WriteJSON(w, result, code)
	}()
	err, client := module.initTempClient(request)
	if err != nil {
		panic(err)
	}
	request.CredentialSecret = strings.TrimSpace(request.CredentialSecret)
	if request.CredentialSecret == "" {
		panic("miss credential secret")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	basePath := global.Env().SystemConfig.WebAppConfig.BasePath
	consoleEndpoint := fmt.Sprintf("%s://%s", scheme, r.Host)
	if len(basePath) > 0 {
		consoleEndpoint = consoleEndpoint + basePath
	}
	err = kv.AddValue("system", []byte("INFINI_CONSOLE_ENDPOINT"), []byte(consoleEndpoint))
	if err != nil {
		log.Error(err)
	}

	if cfg1.IndexPrefix == "" {
		cfg1.IndexPrefix = ".infini_"
	}
	if cfg1.TemplateName == "" {
		cfg1.TemplateName = ".infini"
	}

	if !cfg1.Enabled {
		cfg1.Enabled = true
	}

	if !cfg1.InitTemplate {
		cfg1.InitTemplate = true
	}

	cfg.Reserved = true
	cfg.Monitored = true
	cfg.Source = elastic.ElasticsearchConfigSourceElasticsearch

	// Prepare the ORM handler
	handler := elastic2.ElasticORM{Client: client, Config: cfg1}

	orm.Register("elastic_setup_"+util.GetUUID(), &handler)
	//validate secret key
	exists, err := validateCredentialSecret(request.CredentialSecret)
	if err != nil && err != errSecretMismatch {
		panic(err)
	}
	if err == errSecretMismatch {
		secretMismatch = true
	}
	// Not exists or secret mismatch, save the credential secret
	if err == errSecretMismatch || !exists {
		h := md5.New()
		rawSecret := []byte(request.CredentialSecret)
		h.Write(rawSecret)
		secret := make([]byte, 32)
		hex.Encode(secret, h.Sum(nil))
		err = credential.InitSecret(nil, secret)
		if err != nil {
			panic(err)
		}
	}
	// Prepare the Elasticsearch configuration
	security2.InitSchema()
	elastic2.InitSchema()
	toSaveCfg := cfg
	runtimeCfg := cfg
	oldCfg := elastic.ElasticsearchConfig{}
	oldCfg.ID = toSaveCfg.ID
	_, _ = orm.GetV2(orm.NewContext(), &oldCfg)
	// If the old configuration exists, update it with the new values
	if oldCfg.Name != "" {
		toSaveCfg = oldCfg
		toSaveCfg.Endpoint = cfg.Endpoint
		toSaveCfg.Schema = cfg.Schema
		toSaveCfg.Host = cfg.Host
		toSaveCfg.Source = cfg.Source
		toSaveCfg.Version = cfg.Version
		toSaveCfg.Distribution = cfg.Distribution
		runtimeCfg = toSaveCfg
	}
	if request.Cluster.Username != "" || request.Cluster.Password != "" {
		var reuseOldCred = false
		if oldCfg.CredentialID != "" && !secretMismatch {
			basicAuth, _ := elastic1.GetBasicAuth(&oldCfg)
			if basicAuth != nil {
				if basicAuth.Username == request.Cluster.Username && basicAuth.Password.Get() == request.Cluster.Password {
					reuseOldCred = true
				}
			}
		}
		if reuseOldCred {
			toSaveCfg.CredentialID = oldCfg.CredentialID
		} else {
			credId := createCred("INFINI_SYSTEM", request.Cluster.Username, request.Cluster.Password)
			cfg.CredentialID = credId
			toSaveCfg.CredentialID = credId
			toSaveCfg.BasicAuth = nil
		}
		runtimeCfg.BasicAuth = cfg.BasicAuth
		runtimeCfg.CredentialID = toSaveCfg.CredentialID
	}

	// Process the cluster configuration
	t := time.Now()
	toSaveCfg.MetadataConfigs = &elastic.MetadataConfig{
		HealthCheck: elastic.TaskConfig{
			Enabled:  true,
			Interval: "10s",
		},
		ClusterSettingsCheck: elastic.TaskConfig{
			Enabled:  true,
			Interval: "10s",
		},
		MetadataRefresh: elastic.TaskConfig{
			Enabled:  true,
			Interval: "10s",
		},
		NodeAvailabilityCheck: elastic.TaskConfig{
			Enabled:  true,
			Interval: "10s",
		},
	}
	toSaveCfg.MonitorConfigs = &elastic.MonitorConfig{
		ClusterStats: elastic.TaskConfig{
			Enabled:  true,
			Interval: "10s",
		},
		NodeStats: elastic.TaskConfig{
			Enabled:  true,
			Interval: "10s",
		},
		ClusterHealth: elastic.TaskConfig{
			Enabled:  true,
			Interval: "10s",
		},
		IndexStats: elastic.TaskConfig{
			Enabled:  true,
			Interval: "10s",
		},
	}
	toSaveCfg.Created = &t
	err = orm.Save(orm.NewContext(), &toSaveCfg)
	if err != nil {
		panic(err)
	}
	previousAgentCredentialID := toSaveCfg.AgentCredentialID
	previousNoDefaultAuthForAgent := toSaveCfg.NoDefaultAuthForAgent
	err = elastic3.EnsureManagedAgentCredential(&runtimeCfg, oldCfg.Name)
	if err != nil {
		panic(err)
	}
	toSaveCfg.AgentCredentialID = runtimeCfg.AgentCredentialID
	toSaveCfg.NoDefaultAuthForAgent = runtimeCfg.NoDefaultAuthForAgent
	if previousAgentCredentialID != toSaveCfg.AgentCredentialID || previousNoDefaultAuthForAgent != toSaveCfg.NoDefaultAuthForAgent {
		err = orm.Save(orm.NewContext(), &toSaveCfg)
		if err != nil {
			panic(err)
		}
	}
	if meta := elastic.GetMetadata(runtimeCfg.ID); meta != nil && meta.Config != nil {
		meta.Config.AgentCredentialID = runtimeCfg.AgentCredentialID
		meta.Config.NoDefaultAuthForAgent = runtimeCfg.NoDefaultAuthForAgent
	}
	elastic.UpdateConfig(runtimeCfg)
	if err := EnsureSystemClusterBasicAuth(); err != nil {
		panic(err)
	}

	if request.shouldResetBootstrapUser() {
		if err := upsertBootstrapUser(request.BootstrapUsername, request.BootstrapPassword); err != nil {
			panic(err)
		}
	}
	err = keystore.SetValue("SYSTEM_CLUSTER_PASS", []byte(cfg.BasicAuth.Password.Get()))
	if err != nil {
		panic(err)
	}

	//save to local file
	file := path.Join(global.Env().GetConfigDir(), "system_config.yml")
	_, err = util.FilePutContent(file, fmt.Sprintf("configs.template:\n  - name: \"system\"\n    path: ./config/system_config.tpl\n    variable:\n      "+
		"CLUSTER_ID: %v\n      CLUSTER_ENDPOINT: [%v]\n      "+
		"CLUSTER_USER: \"%v\"\n      CLUSTER_VER: \"%v\"\n      CLUSTER_DISTRIBUTION: \"%v\"\n      INDEX_PREFIX: \"%v\"",
		GlobalSystemElasticsearchID, strings.Join(cfg.GetAllEndpoints(), ","), cfg.BasicAuth.Username, cfg.Version, cfg.Distribution, cfg1.IndexPrefix))
	if err != nil {
		panic(err)
	}

	//place setup lock file
	setupLock := path.Join(global.Env().GetDataDir(), ".setup_lock")
	_, err = util.FilePutContent(setupLock, time.Now().String())
	if err != nil {
		panic(err)
	}
	global.Env().CheckSetup()

	// Credential migration and post-setup module initialization must both finish
	// before managed Gateway registration is enabled. The setup HTTP response can
	// return immediately; the registration endpoint remains pending in the meantime.
	InvokeSetupCallbackAsync(
		func() error { return updateCredentialState(secretMismatch, credentialInvalidationCutoff) },
		func() {
			if !areSystemTemplatesInitialized() {
				log.Error("Console setup completed without all required system templates; managed Gateway registration remains disabled")
				return
			}
			MarkConsoleReady()
			log.Info("Console setup initialization is complete; managed Gateway registration is ready")
		},
	)

	success = true
}

// validateSecret validates the provided credential secret against the stored secret.
func (module *Module) validateSecret(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	request := &SetupRequest{}
	err := module.DecodeJSON(r, request)
	if err != nil {
		module.WriteError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	err, client := module.initTempClient(request)
	if err != nil {
		module.WriteError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	module.registerORM(client)

	_, err = validateCredentialSecret(request.CredentialSecret)
	if err != nil && err != errSecretMismatch {
		module.WriteError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	module.WriteJSON(w, util.MapStr{
		"success": err == nil,
	}, http.StatusOK)

}

var errSecretMismatch = fmt.Errorf("invalid credential secret")

// validateCredentialSecret checks if the provided credential secret matches the stored secret.
func validateCredentialSecret(credentialSecret string) (bool, error) {
	rkey, err := keystore.GetValue(credential.SecretKey)
	var exists bool
	if err != nil && err != keystore2.ErrKeyDoesntExists {
		return exists, err
	}
	h := md5.New()
	rawSecret := []byte(credentialSecret)
	h.Write(rawSecret)
	secret := make([]byte, 32)
	hex.Encode(secret, h.Sum(nil))
	if err == nil {
		exists = true
		if bytes.Compare(rkey, secret) != 0 {
			return exists, errSecretMismatch
		}
	} else {
		exists = false
		tempCred := credential.Credential{}
		var result orm.Result
		err, result = orm.Search(&tempCred, &orm.Query{
			Size: 1,
		})
		if err != nil {
			return exists, err
		}
		if len(result.Result) > 0 {
			buf := util.MustToJSONBytes(result.Result[0])
			util.MustFromJSONBytes(buf, &tempCred)
			tempCred.SetSecret(secret)
			_, err = tempCred.Decode()
			if err != nil {
				return exists, errSecretMismatch
			}
		}
	}
	return exists, nil
}

// createCred creates a new credential with the given name, username, and password.
func createCred(name, username, password string) string {
	cred := credential.Credential{
		Name: name,
		Type: credential.BasicAuth,
		Tags: []string{"infini", "system"},
		Payload: map[string]interface{}{
			"basic_auth": map[string]interface{}{
				"username": username,
				"password": password,
			},
		},
	}
	cred.ID = util.GetUUID()
	err := cred.Encode()
	if err != nil {
		panic(err)
	}

	now := time.Now()
	cred.Created = &now
	cred.Updated = &now
	err = orm.Save(orm.NewContext(), &cred)
	if err != nil {
		panic(err)
	}
	return cred.ID
}

func updateCredentialState(secretMismatch bool, cutoff time.Time) error {
	q := util.MapStr{
		"query": util.MapStr{
			"range": util.MapStr{
				"created": util.MapStr{
					"lte": cutoff.Format(time.RFC3339Nano),
				},
			},
		},
		"script": util.MapStr{
			"source": fmt.Sprintf("ctx._source['invalid'] = %v", secretMismatch),
		},
	}
	return orm.UpdateBy(credential.Credential{}, util.MustToJSONBytes(q))
}

// getYamlData reads a YAML file from the setup directory and returns its content as a byte slice.
func getYamlData(filename string) []byte {
	baseDir := path.Join(global.Env().GetConfigDir(), "setup")
	filePath := path.Join(baseDir, "common", "data", filename)
	content, err := ioutil.ReadFile(filePath)
	if err != nil {
		log.Errorf("Error reading YAML file:", err)
		return nil
	}
	// convert newlines to \n
	escapedContent := bytes.ReplaceAll(content, []byte("\n"), []byte("\\n"))
	// escape double quotes
	escapedContent = bytes.ReplaceAll(escapedContent, []byte("\""), []byte("\\\""))
	return escapedContent
}

// initializeTemplate initializes the template based on the request.
func (module *Module) initializeTemplate(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	if !global.Env().SetupRequired() {
		module.WriteError(w, "setup not permitted", http.StatusInternalServerError)
		return
	}

	// recover from panic and return error message
	defer func() {
		if !global.Env().IsDebug {
			if v := recover(); v != nil {
				module.WriteJSON(w, util.MapStr{
					"success": false,
					"log":     fmt.Sprintf("%v", v),
				}, http.StatusOK)
			}
		}

	}()

	request := &SetupRequest{}
	err := module.DecodeJSON(r, request)
	if err != nil {
		panic(err)
	}

	ver := elastic.GetClient(GlobalSystemElasticsearchID).GetVersion()
	if ver.Distribution == "" {
		ver.Distribution = elastic.Elasticsearch
	}
	baseDir := path.Join(global.Env().GetConfigDir(), "setup")
	var (
		dslTplFileName   = "noop.tpl"
		useCommon        = true
		rollupEnabled    = false
		agentUsername    = request.Cluster.Username
		agentPassword    = request.Cluster.Password
		agentPasswordKey = "SYSTEM_CLUSTER_PASS"
	)
	if large, _ := util.VersionCompare(ver.Number, "1.12.1"); large >= 0 {
		rollupEnabled = true
	}
	switch request.InitializeTemplate {
	case "template_ilm":
		useCommon = false
		dslTplFileName = "template_ilm.tpl"
		if ver.Distribution == elastic.Easysearch {
			if rollupEnabled {
				dslTplFileName = "template_ilm_1_12_1.tpl"
			}
		}
		elastic2.InitTemplate(true)
	case "rollup":
		if ver.Distribution == elastic.Easysearch {
			if rollupEnabled {
				useCommon = false
				dslTplFileName = "template_rollup.tpl"
			}
		}
	case "alerting":
		dslTplFileName = "alerting.tpl"
		if localizedTemplate := resolveAlertingTemplateByLanguage(strings.TrimSpace(request.Language)); localizedTemplate != "" {
			dslTplFileName = localizedTemplate
		}
	case "insight":
		dslTplFileName = "insight.tpl"
	case "view":
		dslTplFileName = "view.tpl"
	case "agent":
		if ver.Distribution == elastic.Easysearch {
			agentPassword, err = getOrCreateIngestPassword()
			if err != nil {
				panic(err)
			}
			agentUsername = ingestUser
			agentPasswordKey = systemClusterIngestPasswordKey
			client := elastic.GetClient(GlobalSystemElasticsearchID)
			_, err = client.GetPrivileges()
			if err != nil {
				panic(err)
			}
			err = initIngestUser(client, cfg1.IndexPrefix, agentUsername, agentPassword)
			if err != nil {
				panic(err)
			}
		}
		dslTplFileName = "agent.tpl"
	default:
		panic(fmt.Sprintf("unsupport template name [%s]", request.InitializeTemplate))
	}

	if useCommon {
		baseDir = path.Join(baseDir, "common")
	} else {
		baseDir = path.Join(baseDir, ver.Distribution)
	}

	docType := "_doc"
	switch ver.Distribution {
	case elastic.Elasticsearch:
		majorVersion := elastic.GetClient(GlobalSystemElasticsearchID).GetMajorVersion()
		if !useCommon {
			if majorVersion == 6 {
				baseDir = path.Join(baseDir, "v6")
			} else if majorVersion <= 5 {
				baseDir = path.Join(baseDir, "v5")
			}
		}
		if majorVersion < 7 {
			docType = "doc"
		}
		break
	case elastic.Easysearch:
		break
	case elastic.Opensearch:
		break
	}

	systemClient := elastic.GetClient(GlobalSystemElasticsearchID)
	primaryShards, autoExpandReplicas, err := resolveSetupTemplateSettings(systemClient, request)
	if err != nil {
		panic(err)
	}
	relayPartitionSize := ResolveRelayPartitionSize(systemClient)

	dslTplFile := path.Join(baseDir, dslTplFileName)
	if request.InitializeTemplate == "alerting" && !util.FileExists(dslTplFile) {
		dslTplFileName = "alerting.tpl"
		dslTplFile = path.Join(baseDir, dslTplFileName)
	}
	if !util.FileExists(dslTplFile) {
		panic(errors.Errorf("template file %v for setup was missing", dslTplFile))
	}

	var dsl []byte
	dsl, err = util.FileGetContent(dslTplFile)
	if err != nil {
		panic(err)
	}

	if len(dsl) == 0 {
		panic(fmt.Sprintf("got empty template [%s]", dslTplFile))
	}

	var tpl *fasttemplate.Template
	tpl, err = fasttemplate.NewTemplate(string(dsl), "$[[", "]]")
	if err != nil {
		module.WriteJSON(w, util.MapStr{
			"success": false,
			"log":     fmt.Sprintf("new fasttemplate [%s] error: ", err.Error()),
		}, http.StatusOK)
		return
	}

	output := tpl.ExecuteFuncString(func(w io.Writer, tag string) (int, error) {
		switch tag {
		case "SETUP_SYSTEM_INGEST_CONFIG":
			return w.Write(getYamlData("system_ingest_config.dat"))
		case "SETUP_TASK_CONFIG_TPL":
			return w.Write(getYamlData("task_config_tpl.dat"))
		case "SETUP_GATEWAY_RELAY_CONFIG":
			return w.Write(getYamlData("gateway_relay.dat"))
		case "SETUP_GATEWAY_MIGRATION_CONFIG":
			return w.Write(getYamlData("gateway_migration.dat"))
		}
		//ignore unresolved variable
		return w.Write([]byte("$[[" + tag + "]]"))
	})

	output, err = fasttemplate.ExecuteFuncNetestStringWithErr(output, "$[[", "]]", func(w io.Writer, tag string) (int, error) {
		switch tag {
		case "SETUP_ES_USERNAME":
			return w.Write([]byte(request.Cluster.Username))
		case "SETUP_ES_PASSWORD":
			return w.Write([]byte(request.Cluster.Password))
		case "SETUP_AGENT_USERNAME":
			return w.Write([]byte(agentUsername))
		case "SETUP_AGENT_PASSWORD_KEY":
			return w.Write([]byte(agentPasswordKey))
		case "SETUP_SCHEME":
			return w.Write([]byte(request.Cluster.Schema))
		case "SETUP_ENDPOINTS":
			endpoints := make([]string, 0, len(request.Cluster.Hosts))
			for _, host := range request.Cluster.Hosts {
				endpoints = append(endpoints, fmt.Sprintf("%s://%s", request.Cluster.Schema, host))
			}
			endpointBytes := util.MustToJSONBytes(endpoints)
			endpointBytes = bytes.ReplaceAll(endpointBytes, []byte("\""), []byte("\\\""))
			return w.Write(endpointBytes)
		case "SETUP_HOSTS":
			hostsBytes := util.MustToJSONBytes(request.Cluster.Hosts)
			hostsBytes = bytes.ReplaceAll(hostsBytes, []byte("\""), []byte("\\\""))
			return w.Write(hostsBytes)
		case "SETUP_TEMPLATE_NAME":
			return w.Write([]byte(cfg1.TemplateName))
		case "SETUP_INDEX_PREFIX":
			return w.Write([]byte(cfg1.IndexPrefix))
		case "SETUP_RESOURCE_ID":
			return w.Write([]byte(cfg.ID))
		case "SETUP_RESOURCE_NAME":
			return w.Write([]byte(cfg.Name))
		case "SETUP_USER_ID":
			return w.Write([]byte("default_user_" + request.BootstrapUsername))
		case "SETUP_USERNAME":
			return w.Write([]byte(request.BootstrapUsername))
		case "SETUP_DOC_TYPE":
			return w.Write([]byte(docType))
		case "SETUP_PRIMARY_SHARDS":
			return w.Write([]byte(strconv.Itoa(primaryShards)))
		case "SETUP_AUTO_EXPAND_REPLICAS":
			return w.Write([]byte(autoExpandReplicas))
		case "SETUP_RELAY_PARTITION_SIZE":
			return w.Write([]byte(strconv.Itoa(relayPartitionSize)))
		}
		//ignore unresolved variable
		return w.Write([]byte("$[[" + tag + "]]"))
	})
	br := bytes.NewReader([]byte(output))
	scanner := bufio.NewScanner(br)
	scanner.Buffer(make([]byte, 10*1024*1024), 10*1024*1024)
	scanner.Split(bufio.ScanLines)
	var lines []string
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if request.Cluster.Endpoint != "" && request.Cluster.Host == "" {
		uri, err := uri2.Parse(request.Cluster.Endpoint)
		if err != nil {
			panic(err)
		}
		request.Cluster.Host = uri.Host
		request.Cluster.Schema = uri.Scheme
	}
	var setupHTTPPool = fasthttp.NewRequestResponsePool("setup")
	req := setupHTTPPool.AcquireRequest()
	res := setupHTTPPool.AcquireResponse()

	defer setupHTTPPool.ReleaseRequest(req)
	defer setupHTTPPool.ReleaseResponse(res)

	_, err, _ = replay.ReplayLines(req, res, pipeline.AcquireContext(pipeline.PipelineConfigV2{}), lines, request.Cluster.Schema, request.Cluster.Host, request.Cluster.Username, request.Cluster.Password)
	if err != nil {
		module.WriteJSON(w, util.MapStr{
			"success": false,
			"log":     fmt.Sprintf("initalize template [%s] error: ", err.Error()),
		}, http.StatusOK)
		return
	}

	if request.InitializeTemplate == "rollup" && request.EnableRollup {
		err = systemClient.UpdateClusterSettings(util.MustToJSONBytes(util.MapStr{
			"persistent": util.MapStr{
				"rollup": util.MapStr{
					"search": util.MapStr{
						"enabled": "true",
					},
					"hours_before": "24",
				},
			},
		}))
		if err != nil {
			module.WriteJSON(w, util.MapStr{
				"success": false,
				"log":     fmt.Sprintf("initalize rollup settings failed: %v", err),
			}, http.StatusOK)
			return
		}
	}

	// Track template completion for setup diagnostics only. The managed Gateway
	// registration gate is opened after /setup/_initialize has completed its
	// credential migration and post-setup module initialization.
	markSystemTemplateInitialized(request.InitializeTemplate)

	module.WriteJSON(w, util.MapStr{
		"success": true,
		"log":     fmt.Sprintf("initalize template [%s] succeed", request.InitializeTemplate),
	}, http.StatusOK)

}

// initIngestUser initializes the ingest user with the required permissions for writing metrics and logs.
func initIngestUser(client elastic.API, indexPrefix string, username, password string) error {
	roleBody := util.MustToJSONBytes(buildIngestRoleBody(indexPrefix))
	err := client.PutRole(username, roleBody)
	if err != nil {
		return fmt.Errorf("failed to create ingest role: %w", err)
	}
	userBody := util.MustToJSONBytes(util.MapStr{
		"roles":    []string{username},
		"password": password,
	})
	err = client.PutUser(username, userBody)
	if err != nil {
		return fmt.Errorf("failed to create ingest user: %w", err)
	}
	return nil
}

func buildIngestRoleBody(indexPrefix string) util.MapStr {
	return util.MapStr{
		"cluster": []string{
			"cluster_monitor",
			"cluster_composite_ops",
		},
		"description": "Provide the minimum permissions for INFINI AGENT to write metrics and logs",
		"indices": []util.MapStr{
			{
				"names": []string{
					"*",
				},
				"query":          "",
				"field_security": []string{},
				"field_mask":     []string{},
				"privileges": []string{
					"manage_aliases",
				},
			},
			{
				"names": []string{
					fmt.Sprintf("%slogs*", indexPrefix),
					fmt.Sprintf("%smetrics*", indexPrefix),
				},
				"query":          "",
				"field_security": []string{},
				"field_mask":     []string{},
				"privileges": []string{
					"create_index",
					"index",
					"manage_aliases",
					"write",
				},
			},
		},
	}
}

func resolveAlertingTemplateByLanguage(language string) string {
	switch {
	case strings.HasPrefix(strings.ToLower(language), "zh"):
		return "alerting.zh-CN.tpl"
	case strings.HasPrefix(strings.ToLower(language), "en"):
		return "alerting.en-US.tpl"
	default:
		return ""
	}
}
