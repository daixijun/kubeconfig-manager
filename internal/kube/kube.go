// Package kube provides the core kubeconfig management logic:
// load/save with backups, listing, importing (merging), deleting,
// renaming, editing, switching and exporting kubeconfig entries.
package kube

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// ConflictPolicy controls how name conflicts are handled during import.
type ConflictPolicy string

const (
	// ConflictRename keeps existing entries and renames imported ones (name-1, name-2, ...).
	ConflictRename ConflictPolicy = "rename"
	// ConflictOverwrite replaces existing entries with the imported ones.
	ConflictOverwrite ConflictPolicy = "overwrite"
)

const backupDirname = "kube-backup"
const maxBackups = 20

// ContextInfo is the summary of one context shown in the UI table.
type ContextInfo struct {
	Name      string `json:"name"`
	Cluster   string `json:"cluster"`
	Server    string `json:"server"`
	User      string `json:"user"`
	Namespace string `json:"namespace"`
	AuthType  string `json:"authType"`
	Current   bool   `json:"current"`
}

// ContextDetail holds the editable fields of a context for the edit form.
type ContextDetail struct {
	Name                  string `json:"name"`
	Server                string `json:"server"`
	Namespace             string `json:"namespace"`
	AuthType              string `json:"authType"`
	Token                 string `json:"token"`
	Username              string `json:"username"`
	Password              string `json:"password"`
	InsecureSkipTLSVerify bool   `json:"insecureSkipTlsVerify"`
	// ClientCertificate is the certificate file path when the credential is
	// path-based; ClientCert/ClientKey expose the PEM content of the inline
	// client-certificate-data / client-key-data fields.
	ClientCertificate string `json:"clientCertificate"`
	ClientCert        string `json:"clientCert"`
	ClientKey         string `json:"clientKey"`
	// CertificateAuthority is the CA file path when path-based;
	// CertificateAuthorityData exposes the decoded PEM of the cluster's
	// certificate-authority-data field.
	CertificateAuthority     string `json:"certificateAuthority"`
	CertificateAuthorityData string `json:"certificateAuthorityData"`
	ExecCommand              string `json:"execCommand"`
}

// UpdateFields carries optional edits; nil fields are left untouched.
type UpdateFields struct {
	Server                   *string `json:"server"`
	Namespace                *string `json:"namespace"`
	Token                    *string `json:"token"`
	Username                 *string `json:"username"`
	Password                 *string `json:"password"`
	ClientCertData           *string `json:"clientCert"` // PEM text or base64; empty clears the inline data
	ClientKeyData            *string `json:"clientKey"`
	CertificateAuthorityData *string `json:"certificateAuthorityData"`
	InsecureSkipTLSVerify    *bool   `json:"insecureSkipTlsVerify"`
}

// ImportResult summarizes what an import changed.
type ImportResult struct {
	Added       []string `json:"added"`       // contexts added under their original name
	Renamed     []string `json:"renamed"`     // "new <- old" entries
	Overwritten []string `json:"overwritten"` // contexts that replaced existing ones
	Unchanged   []string `json:"unchanged"`   // contexts skipped because identical
}

// Manager operates on a single kubeconfig file (usually ~/.kube/config).
type Manager struct {
	Path string
}

// NewManager returns a manager for the kubeconfig the app edits:
// the first path in $KUBECONFIG when set, otherwise ~/.kube/config.
func NewManager() *Manager {
	return &Manager{Path: ResolveConfigPath()}
}

// ResolveConfigPath implements the same resolution order as kubectl for a
// single file: first entry of $KUBECONFIG, else ~/.kube/config.
func ResolveConfigPath() string {
	if env := os.Getenv("KUBECONFIG"); env != "" {
		first := env
		if i := strings.Index(env, string(os.PathListSeparator)); i >= 0 {
			first = env[:i]
		}
		if first != "" {
			return first
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "kubeconfig"
	}
	return filepath.Join(home, ".kube", "config")
}

// Load reads and parses the managed kubeconfig file.
// A missing file yields an empty config rather than an error.
func (m *Manager) Load() (*clientcmdapi.Config, error) {
	data, err := os.ReadFile(m.Path)
	if os.IsNotExist(err) {
		return clientcmdapi.NewConfig(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", m.Path, err)
	}
	cfg, err := clientcmd.Load(data)
	if err != nil {
		return nil, fmt.Errorf("解析 kubeconfig 失败: %w", err)
	}
	return cfg, nil
}

// Save serializes cfg to the managed file, creating a timestamped backup of
// the previous content first, and pruning old backups beyond maxBackups.
func (m *Manager) Save(cfg *clientcmdapi.Config) error {
	if err := m.backup(); err != nil {
		return err
	}
	if err := m.write(cfg); err != nil {
		return err
	}
	m.pruneBackups()
	return nil
}

// write serializes cfg to the managed file without creating a backup.
func (m *Manager) write(cfg *clientcmdapi.Config) error {
	data, err := clientcmd.Write(*cfg)
	if err != nil {
		return fmt.Errorf("序列化 kubeconfig 失败: %w", err)
	}
	if dir := filepath.Dir(m.Path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("创建目录 %s 失败: %w", dir, err)
		}
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(m.Path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.WriteFile(m.Path, data, mode); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", m.Path, err)
	}
	return nil
}

func (m *Manager) backup() error {
	info, err := os.Stat(m.Path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("检查 %s 失败: %w", m.Path, err)
	}
	data, err := os.ReadFile(m.Path)
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %w", m.Path, err)
	}
	dir := filepath.Join(filepath.Dir(m.Path), backupDirname)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建备份目录失败: %w", err)
	}
	name := fmt.Sprintf("kubeconfig-%s.yaml", time.Now().Format("20060102-150405"))
	dst := filepath.Join(dir, name)
	if err := os.WriteFile(dst, data, info.Mode().Perm()); err != nil {
		return fmt.Errorf("写入备份 %s 失败: %w", dst, err)
	}
	return nil
}

func (m *Manager) pruneBackups() {
	dir := filepath.Join(filepath.Dir(m.Path), backupDirname)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var backups []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "kubeconfig-") {
			backups = append(backups, e.Name())
		}
	}
	sort.Strings(backups)
	for len(backups) > maxBackups {
		_ = os.Remove(filepath.Join(dir, backups[0]))
		backups = backups[1:]
	}
}

// ListContexts returns all contexts sorted by name.
func (m *Manager) ListContexts() ([]ContextInfo, error) {
	cfg, err := m.Load()
	if err != nil {
		return nil, err
	}
	var list []ContextInfo
	for name, ctx := range cfg.Contexts {
		info := ContextInfo{
			Name:      name,
			Cluster:   ctx.Cluster,
			User:      ctx.AuthInfo,
			Namespace: ctx.Namespace,
			Current:   name == cfg.CurrentContext,
		}
		if ctx.Namespace == "" {
			info.Namespace = "default"
		}
		if cluster := cfg.Clusters[ctx.Cluster]; cluster != nil {
			info.Server = cluster.Server
		}
		if auth := cfg.AuthInfos[ctx.AuthInfo]; auth != nil {
			info.AuthType = authType(auth)
		}
		list = append(list, info)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list, nil
}

func authType(auth *clientcmdapi.AuthInfo) string {
	switch {
	case auth.Exec != nil:
		return "exec"
	case auth.AuthProvider != nil:
		return auth.AuthProvider.Name
	case len(auth.ClientCertificateData) > 0 || auth.ClientCertificate != "":
		return "client-cert"
	case auth.Token != "" || auth.TokenFile != "":
		return "token"
	case auth.Username != "" || auth.Password != "":
		return "basic"
	default:
		return "none"
	}
}

// GetContextDetail returns the editable fields of one context.
func (m *Manager) GetContextDetail(name string) (*ContextDetail, error) {
	cfg, err := m.Load()
	if err != nil {
		return nil, err
	}
	ctx := cfg.Contexts[name]
	if ctx == nil {
		return nil, fmt.Errorf("context %q 不存在", name)
	}
	detail := &ContextDetail{
		Name:      name,
		Namespace: ctx.Namespace,
	}
	if cluster := cfg.Clusters[ctx.Cluster]; cluster != nil {
		detail.Server = cluster.Server
		detail.InsecureSkipTLSVerify = cluster.InsecureSkipTLSVerify
		detail.CertificateAuthority = cluster.CertificateAuthority
		if len(cluster.CertificateAuthorityData) > 0 {
			detail.CertificateAuthorityData = string(cluster.CertificateAuthorityData)
		}
	}
	if auth := cfg.AuthInfos[ctx.AuthInfo]; auth != nil {
		detail.AuthType = authType(auth)
		detail.Token = auth.Token
		detail.Username = auth.Username
		detail.Password = auth.Password
		detail.ClientCertificate = auth.ClientCertificate
		if len(auth.ClientCertificateData) > 0 {
			detail.ClientCert = string(auth.ClientCertificateData)
		}
		if len(auth.ClientKeyData) > 0 {
			detail.ClientKey = string(auth.ClientKeyData)
		}
		if auth.Exec != nil {
			detail.ExecCommand = strings.Join(append([]string{auth.Exec.Command}, auth.Exec.Args...), " ")
		}
	}
	return detail, nil
}

// SwitchContext sets the current context and saves. Switching only rewrites
// the current-context line, so no backup is created.
func (m *Manager) SwitchContext(name string) error {
	cfg, err := m.Load()
	if err != nil {
		return err
	}
	if cfg.Contexts[name] == nil {
		return fmt.Errorf("context %q 不存在", name)
	}
	cfg.CurrentContext = name
	return m.write(cfg)
}

// Import parses kubeconfig content and merges its contexts/clusters/users
// into the managed config according to the conflict policy. Entries that
// already exist byte-for-byte are skipped and reported as unchanged.
func (m *Manager) Import(content string, policy ConflictPolicy) (*ImportResult, error) {
	src, err := clientcmd.Load([]byte(content))
	if err != nil {
		return nil, fmt.Errorf("导入的内容不是有效的 kubeconfig: %w", err)
	}
	if len(src.Contexts) == 0 {
		return nil, fmt.Errorf("导入的内容中没有 context")
	}
	cfg, err := m.Load()
	if err != nil {
		return nil, err
	}

	result := &ImportResult{}

	// Resolve cluster/user names first; context references are rewritten
	// through these maps so an imported context always carries its own
	// cluster/user entries along.
	clusterNames := resolveNames(cfg.Clusters, src.Clusters, policy)
	authNames := resolveNames(cfg.AuthInfos, src.AuthInfos, policy)

	// Final cluster/user names actually referenced by accepted contexts;
	// unreferenced ones (e.g. from unchanged skips) are not copied over.
	usedClusters := make(map[string]bool)
	usedAuths := make(map[string]bool)

	// The imported current-context, mapped to its final name. It is adopted
	// only when the managed config has no current context yet (e.g. first
	// import into an empty file); otherwise imports never change it.
	importedCurrent := ""

	for _, name := range sortedKeys(src.Contexts) {
		ctx := src.Contexts[name]
		finalName := name
		skip := false
		if existing := cfg.Contexts[name]; existing != nil {
			if sameTriple(cfg, existing, src, ctx) {
				result.Unchanged = append(result.Unchanged, name)
				skip = true
			} else if policy == ConflictRename {
				finalName = uniqueName(name, contextsKeySet(cfg.Contexts))
				result.Renamed = append(result.Renamed, fmt.Sprintf("%s <- %s", finalName, name))
			} else {
				result.Overwritten = append(result.Overwritten, name)
			}
		} else {
			result.Added = append(result.Added, name)
		}
		if name == src.CurrentContext {
			importedCurrent = finalName
		}
		if skip {
			continue
		}

		newCtx := ctx.DeepCopy()
		newCtx.LocationOfOrigin = ""
		newCtx.Cluster = clusterNames[ctx.Cluster]
		newCtx.AuthInfo = authNames[ctx.AuthInfo]
		cfg.Contexts[finalName] = newCtx
		usedClusters[newCtx.Cluster] = true
		usedAuths[newCtx.AuthInfo] = true
	}

	for srcName, cluster := range src.Clusters {
		final := clusterNames[srcName]
		if final == "" || !usedClusters[final] {
			continue
		}
		c := cluster.DeepCopy()
		c.LocationOfOrigin = ""
		cfg.Clusters[final] = c
	}
	for srcName, auth := range src.AuthInfos {
		final := authNames[srcName]
		if final == "" || !usedAuths[final] {
			continue
		}
		a := auth.DeepCopy()
		a.LocationOfOrigin = ""
		cfg.AuthInfos[final] = a
	}

	if cfg.CurrentContext == "" && importedCurrent != "" {
		cfg.CurrentContext = importedCurrent
	}

	if err := m.Save(cfg); err != nil {
		return nil, err
	}
	return result, nil
}

// resolveNames maps every source entry name to its final name. Under the
// rename policy conflicts get a "-1"/"-2" suffix; under overwrite the
// original name is kept and the existing entry is replaced on save.
func resolveNames[V any](dst, src map[string]V, policy ConflictPolicy) map[string]string {
	mapping := make(map[string]string, len(src))
	taken := make(map[string]bool, len(dst)+len(src))
	for name := range dst {
		taken[name] = true
	}
	for _, name := range sortedKeys(src) {
		if _, exists := dst[name]; exists && policy == ConflictRename {
			mapping[name] = uniqueName(name, taken)
		} else {
			mapping[name] = name
		}
		taken[mapping[name]] = true
	}
	return mapping
}

// sameTriple reports whether an existing context entry is content-identical
// to the imported one, comparing the context plus its cluster and user.
func sameTriple(dst *clientcmdapi.Config, existing *clientcmdapi.Context,
	src *clientcmdapi.Config, imported *clientcmdapi.Context) bool {
	if existing.Namespace != imported.Namespace ||
		existing.Cluster != imported.Cluster ||
		existing.AuthInfo != imported.AuthInfo {
		return false
	}
	if !reflect.DeepEqual(stripCluster(dst.Clusters[existing.Cluster]), stripCluster(src.Clusters[imported.Cluster])) {
		return false
	}
	return reflect.DeepEqual(stripAuth(dst.AuthInfos[existing.AuthInfo]), stripAuth(src.AuthInfos[imported.AuthInfo]))
}

func stripCluster(c *clientcmdapi.Cluster) *clientcmdapi.Cluster {
	if c == nil {
		return nil
	}
	cp := c.DeepCopy()
	cp.LocationOfOrigin = ""
	return cp
}

func stripAuth(a *clientcmdapi.AuthInfo) *clientcmdapi.AuthInfo {
	if a == nil {
		return nil
	}
	cp := a.DeepCopy()
	cp.LocationOfOrigin = ""
	return cp
}

func contextsKeySet(m map[string]*clientcmdapi.Context) map[string]bool {
	set := make(map[string]bool, len(m))
	for name := range m {
		set[name] = true
	}
	return set
}

func uniqueName(base string, taken map[string]bool) string {
	if !taken[base] {
		return base
	}
	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if !taken[candidate] {
			return candidate
		}
	}
}

// DeleteContext removes a context; with purge it also removes cluster and
// user entries no longer referenced by any remaining context.
func (m *Manager) DeleteContext(name string, purge bool) error {
	cfg, err := m.Load()
	if err != nil {
		return err
	}
	if cfg.Contexts[name] == nil {
		return fmt.Errorf("context %q 不存在", name)
	}
	delete(cfg.Contexts, name)
	if cfg.CurrentContext == name {
		cfg.CurrentContext = ""
	}
	if purge {
		usedClusters := make(map[string]bool)
		usedAuths := make(map[string]bool)
		for _, ctx := range cfg.Contexts {
			usedClusters[ctx.Cluster] = true
			usedAuths[ctx.AuthInfo] = true
		}
		for clusterName := range cfg.Clusters {
			if !usedClusters[clusterName] {
				delete(cfg.Clusters, clusterName)
			}
		}
		for authName := range cfg.AuthInfos {
			if !usedAuths[authName] {
				delete(cfg.AuthInfos, authName)
			}
		}
	}
	return m.Save(cfg)
}

// RenameContext renames a context in place, keeping its references.
func (m *Manager) RenameContext(oldName, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return fmt.Errorf("新名称不能为空")
	}
	cfg, err := m.Load()
	if err != nil {
		return err
	}
	ctx := cfg.Contexts[oldName]
	if ctx == nil {
		return fmt.Errorf("context %q 不存在", oldName)
	}
	if _, exists := cfg.Contexts[newName]; exists && newName != oldName {
		return fmt.Errorf("context %q 已存在", newName)
	}
	delete(cfg.Contexts, oldName)
	cfg.Contexts[newName] = ctx
	if cfg.CurrentContext == oldName {
		cfg.CurrentContext = newName
	}
	return m.Save(cfg)
}

// UpdateContext applies non-nil field edits to a context, its cluster and user.
func (m *Manager) UpdateContext(name string, fields UpdateFields) error {
	cfg, err := m.Load()
	if err != nil {
		return err
	}
	ctx := cfg.Contexts[name]
	if ctx == nil {
		return fmt.Errorf("context %q 不存在", name)
	}
	cluster := cfg.Clusters[ctx.Cluster]
	auth := cfg.AuthInfos[ctx.AuthInfo]

	if fields.Server != nil && cluster != nil {
		cluster.Server = strings.TrimSpace(*fields.Server)
	}
	if fields.InsecureSkipTLSVerify != nil && cluster != nil {
		cluster.InsecureSkipTLSVerify = *fields.InsecureSkipTLSVerify
	}
	if fields.CertificateAuthorityData != nil && cluster != nil {
		data, err := normalizeCertData(*fields.CertificateAuthorityData)
		if err != nil {
			return fmt.Errorf("CA 证书: %w", err)
		}
		cluster.CertificateAuthorityData = data
		if len(data) > 0 {
			// Keep a single source: inline data wins over the file path.
			cluster.CertificateAuthority = ""
		}
	}
	// client-go rejects a cluster that combines insecure-skip-tls-verify with
	// a CA, so refuse the edit instead of writing a config kubectl can't use.
	if cluster != nil &&
		(fields.CertificateAuthorityData != nil || fields.InsecureSkipTLSVerify != nil) &&
		cluster.InsecureSkipTLSVerify &&
		(len(cluster.CertificateAuthorityData) > 0 || cluster.CertificateAuthority != "") {
		return fmt.Errorf("CA 证书与 insecure-skip-tls-verify 不能同时启用")
	}
	if fields.Namespace != nil {
		ctx.Namespace = strings.TrimSpace(*fields.Namespace)
	}
	if fields.Token != nil && auth != nil {
		auth.Token = *fields.Token
	}
	if fields.Username != nil && auth != nil {
		auth.Username = *fields.Username
	}
	if fields.Password != nil && auth != nil {
		auth.Password = *fields.Password
	}
	if fields.ClientCertData != nil && auth != nil {
		data, err := normalizeCertData(*fields.ClientCertData)
		if err != nil {
			return fmt.Errorf("客户端证书: %w", err)
		}
		auth.ClientCertificateData = data
		if len(data) > 0 {
			// Keep a single source of the credential: inline data wins.
			auth.ClientCertificate = ""
		}
	}
	if fields.ClientKeyData != nil && auth != nil {
		data, err := normalizeCertData(*fields.ClientKeyData)
		if err != nil {
			return fmt.Errorf("客户端私钥: %w", err)
		}
		auth.ClientKeyData = data
		if len(data) > 0 {
			auth.ClientKey = ""
		}
	}
	if auth != nil && (fields.ClientCertData != nil || fields.ClientKeyData != nil) {
		hasCert := len(auth.ClientCertificateData) > 0 || auth.ClientCertificate != ""
		hasKey := len(auth.ClientKeyData) > 0 || auth.ClientKey != ""
		if hasCert != hasKey {
			return fmt.Errorf("客户端证书与私钥需成对配置")
		}
	}
	return m.Save(cfg)
}

// KubeconfigSummary describes the context a pasted kubeconfig would feed
// into the edited one, as the edit modal previews before saving.
type KubeconfigSummary struct {
	Contexts int    `json:"contexts"` // contexts in the pasted content
	Source   string `json:"source"`   // the one that gets applied
	// Picked tells why Source was chosen: "name" (the edited context's own
	// name), "only" (the single context of the content) or "current" (the
	// content's current-context).
	Picked      string `json:"picked"`
	Cluster     string `json:"cluster"`
	AuthInfo    string `json:"authInfo"`
	Server      string `json:"server"`
	Namespace   string `json:"namespace"`
	AuthType    string `json:"authType"`
	ExecCommand string `json:"execCommand"`
}

// ReplaceResult reports what ReplaceContext wrote.
type ReplaceResult struct {
	Source string `json:"source"` // the pasted context that was applied
	// Cluster and AuthInfo are the entry names the edited context references
	// afterwards; the pasted names when nothing forced a rename.
	Cluster  string `json:"cluster"`
	AuthInfo string `json:"authInfo"`
	// RenamedCluster / RenamedAuth hold the pasted entry name when it was
	// taken by an entry other contexts share, so the new one got a "-N"
	// name instead.
	RenamedCluster string `json:"renamedCluster"`
	RenamedAuth    string `json:"renamedAuth"`
	// RemovedClusters / RemovedAuths list the entries the edited context
	// alone used before and that were dropped once it stopped referencing
	// them.
	RemovedClusters []string `json:"removedClusters"`
	RemovedAuths    []string `json:"removedAuths"`
}

// SummarizeKubeconfig parses a kubeconfig and reports which of its
// contexts ReplaceContext would apply to the context named name, together
// with that context's cluster and user. It fails the way ReplaceContext
// would, so the UI can show the problem before the user saves.
func SummarizeKubeconfig(content, name string) (*KubeconfigSummary, error) {
	_, _, summary, err := resolveReplacement(content, name)
	return summary, err
}

// ReplaceContext rewrites the context name from a pasted kubeconfig. The
// context keeps its name and takes the pasted context's namespace and its
// cluster and user entries whole, with every field they carry (exec and
// auth-provider credentials, proxy and TLS settings included), which is
// what the field-by-field edit form cannot express. Entries that other
// contexts reference are never overwritten: a pasted name that a shared
// entry holds with different content is saved under a "-1" style name
// instead. Entries the edited context alone used are dropped once nothing
// references them.
func (m *Manager) ReplaceContext(name, content string) (*ReplaceResult, error) {
	src, srcCtx, summary, err := resolveReplacement(content, name)
	if err != nil {
		return nil, err
	}
	cfg, err := m.Load()
	if err != nil {
		return nil, err
	}
	ctx := cfg.Contexts[name]
	if ctx == nil {
		return nil, fmt.Errorf("context %q 不存在", name)
	}

	// What the other contexts reference: the edited context's own
	// references do not make an entry shared, as it is about to drop them.
	oldCluster, oldAuth := ctx.Cluster, ctx.AuthInfo
	clusterRefs, authRefs := entryRefs(cfg, name)
	res := &ReplaceResult{Source: summary.Source}
	res.Cluster = placeEntry(cfg.Clusters, clusterRefs, oldCluster, srcCtx.Cluster,
		stripCluster(src.Clusters[srcCtx.Cluster]), sameCluster)
	res.AuthInfo = placeEntry(cfg.AuthInfos, authRefs, oldAuth, srcCtx.AuthInfo,
		stripAuth(src.AuthInfos[srcCtx.AuthInfo]), sameAuth)
	if res.Cluster != srcCtx.Cluster {
		res.RenamedCluster = srcCtx.Cluster
	}
	if res.AuthInfo != srcCtx.AuthInfo {
		res.RenamedAuth = srcCtx.AuthInfo
	}

	merged := srcCtx.DeepCopy()
	merged.LocationOfOrigin = ctx.LocationOfOrigin
	merged.Cluster = res.Cluster
	merged.AuthInfo = res.AuthInfo
	cfg.Contexts[name] = merged

	// The entries the context pointed at before are now orphans unless
	// another context still uses them.
	clusterRefs, authRefs = entryRefs(cfg, "")
	if oldCluster != "" && oldCluster != res.Cluster && clusterRefs[oldCluster] == 0 {
		delete(cfg.Clusters, oldCluster)
		res.RemovedClusters = []string{oldCluster}
	}
	if oldAuth != "" && oldAuth != res.AuthInfo && authRefs[oldAuth] == 0 {
		delete(cfg.AuthInfos, oldAuth)
		res.RemovedAuths = []string{oldAuth}
	}
	if err := m.Save(cfg); err != nil {
		return nil, err
	}
	return res, nil
}

// resolveReplacement parses content and picks the context that is to
// replace the one named name: the one with that name when the content has
// it, else its only context, else its current-context. It also checks
// that the pick is complete, as its cluster and user entries must be part
// of the content, and that client-go would load it.
func resolveReplacement(content, name string) (*clientcmdapi.Config, *clientcmdapi.Context, *KubeconfigSummary, error) {
	src, err := clientcmd.Load([]byte(content))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("内容不是有效的 kubeconfig: %w", err)
	}
	if len(src.Contexts) == 0 {
		return nil, nil, nil, fmt.Errorf("内容中没有 context")
	}
	pick, why := "", ""
	if name != "" {
		if _, ok := src.Contexts[name]; ok {
			pick, why = name, "name"
		}
	}
	if pick == "" && len(src.Contexts) == 1 {
		for n := range src.Contexts {
			pick, why = n, "only"
		}
	}
	if pick == "" && src.CurrentContext != "" {
		if _, ok := src.Contexts[src.CurrentContext]; ok {
			pick, why = src.CurrentContext, "current"
		}
	}
	if pick == "" && len(src.Contexts) == 1 {
		for n := range src.Contexts {
			pick, why = n, "only"
		}
	}
	if pick == "" {
		return nil, nil, nil, fmt.Errorf("内容包含 %d 个 context（%s），请只保留要录入的一个，或设置 current-context",
			len(src.Contexts), strings.Join(sortedKeys(src.Contexts), "、"))
	}
	ctx := src.Contexts[pick]
	cluster := src.Clusters[ctx.Cluster]
	if ctx.Cluster == "" || cluster == nil {
		return nil, nil, nil, fmt.Errorf("context %q 引用的 cluster %q 不在内容中，请粘贴完整的 kubeconfig", pick, ctx.Cluster)
	}
	auth := src.AuthInfos[ctx.AuthInfo]
	if ctx.AuthInfo == "" || auth == nil {
		return nil, nil, nil, fmt.Errorf("context %q 引用的 user %q 不在内容中，请粘贴完整的 kubeconfig", pick, ctx.AuthInfo)
	}
	// The same check UpdateContext makes: client-go refuses a cluster that
	// combines insecure-skip-tls-verify with a CA.
	if cluster.InsecureSkipTLSVerify &&
		(len(cluster.CertificateAuthorityData) > 0 || cluster.CertificateAuthority != "") {
		return nil, nil, nil, fmt.Errorf("CA 证书与 insecure-skip-tls-verify 不能同时启用")
	}
	summary := &KubeconfigSummary{
		Contexts:  len(src.Contexts),
		Source:    pick,
		Picked:    why,
		Cluster:   ctx.Cluster,
		AuthInfo:  ctx.AuthInfo,
		Server:    cluster.Server,
		Namespace: ctx.Namespace,
		AuthType:  authType(auth),
	}
	if auth.Exec != nil {
		summary.ExecCommand = strings.Join(append([]string{auth.Exec.Command}, auth.Exec.Args...), " ")
	}
	return src, ctx, summary, nil
}

// entryRefs counts, per cluster and per user entry name, the contexts that
// reference it, leaving out the context named exclude when it is not "".
func entryRefs(cfg *clientcmdapi.Config, exclude string) (clusters, auths map[string]int) {
	clusters, auths = make(map[string]int), make(map[string]int)
	for name, ctx := range cfg.Contexts {
		if name == exclude {
			continue
		}
		clusters[ctx.Cluster]++
		auths[ctx.AuthInfo]++
	}
	return clusters, auths
}

// placeEntry stores value, the pasted entry named want, in dst and returns
// the name it was stored under: want, unless other contexts reference an
// entry of that name whose content differs, when it is stored under the
// first free "want-N" name. self is the name the edited context references
// at the moment, which it is about to drop: an entry only it uses may be
// taken over by name, which keeps a renamed entry from gaining a new "-N"
// name on every save.
func placeEntry[V any](dst map[string]V, refs map[string]int, self, want string, value V, same func(a, b V) bool) string {
	target := want
	if existing, ok := dst[want]; ok && refs[want] > 0 && !same(existing, value) {
		taken := make(map[string]bool, len(dst))
		for n := range dst {
			taken[n] = true
		}
		if refs[self] == 0 {
			delete(taken, self)
		}
		target = uniqueName(want, taken)
	}
	dst[target] = value
	return target
}

func sameCluster(a, b *clientcmdapi.Cluster) bool {
	return reflect.DeepEqual(stripCluster(a), stripCluster(b))
}

func sameAuth(a, b *clientcmdapi.AuthInfo) bool {
	return reflect.DeepEqual(stripAuth(a), stripAuth(b))
}

// normalizeCertData accepts PEM text ("-----BEGIN …") or the base64 form used
// inside kubeconfig files, and returns the PEM bytes to store in the inline
// client-*-data fields. Empty input clears the credential. PEM content is
// kept with the conventional single trailing newline so saving an untouched
// certificate round-trips byte-identically.
func normalizeCertData(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if !strings.HasPrefix(s, "-----BEGIN") {
		decoded, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return nil, fmt.Errorf("内容不是 PEM 文本，也不是有效的 base64")
		}
		s = string(decoded)
		if !strings.HasPrefix(s, "-----BEGIN") {
			return nil, fmt.Errorf("base64 解码后的内容不是 PEM 格式")
		}
	}
	return []byte(s + "\n"), nil
}

// ExportContexts writes the selected contexts (with their clusters/users and
// full credentials) to a standalone kubeconfig file. An empty destPath picks
// a default name inside ~/Downloads. It returns the path written.
func (m *Manager) ExportContexts(names []string, destPath string) (string, error) {
	out, err := m.buildStandaloneConfig(names)
	if err != nil {
		return "", err
	}

	if destPath == "" {
		destPath = defaultExportPath(names)
	}
	data, err := clientcmd.Write(*out)
	if err != nil {
		return "", fmt.Errorf("序列化导出内容失败: %w", err)
	}
	if dir := filepath.Dir(destPath); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", fmt.Errorf("创建目录 %s 失败: %w", dir, err)
		}
	}
	if err := os.WriteFile(destPath, data, 0o600); err != nil {
		return "", fmt.Errorf("写入 %s 失败: %w", destPath, err)
	}
	return destPath, nil
}

// ContextKubeconfig returns the standalone kubeconfig YAML for one context:
// the same content ExportContexts writes to disk, but as text for the
// clipboard. It contains only that context and the cluster/user it references.
func (m *Manager) ContextKubeconfig(name string) (string, error) {
	out, err := m.buildStandaloneConfig([]string{name})
	if err != nil {
		return "", err
	}
	data, err := clientcmd.Write(*out)
	if err != nil {
		return "", fmt.Errorf("序列化 kubeconfig 失败: %w", err)
	}
	return string(data), nil
}

// buildStandaloneConfig assembles a kubeconfig holding just the named contexts
// with their clusters/users and full credentials.
func (m *Manager) buildStandaloneConfig(names []string) (*clientcmdapi.Config, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("未选择要导出的 context")
	}
	cfg, err := m.Load()
	if err != nil {
		return nil, err
	}
	out := clientcmdapi.NewConfig()
	for _, name := range names {
		ctx := cfg.Contexts[name]
		if ctx == nil {
			return nil, fmt.Errorf("context %q 不存在", name)
		}
		newCtx := ctx.DeepCopy()
		newCtx.LocationOfOrigin = ""
		out.Contexts[name] = newCtx

		if cluster := cfg.Clusters[ctx.Cluster]; cluster != nil {
			c := cluster.DeepCopy()
			c.LocationOfOrigin = ""
			out.Clusters[newCtx.Cluster] = c
		}
		if auth := cfg.AuthInfos[ctx.AuthInfo]; auth != nil {
			a := auth.DeepCopy()
			a.LocationOfOrigin = ""
			out.AuthInfos[newCtx.AuthInfo] = a
		}
	}
	out.CurrentContext = names[0]
	return out, nil
}

// SuggestedExportName returns the default file name (no directory) offered
// when exporting the given contexts.
func SuggestedExportName(names []string) string {
	if len(names) == 1 {
		return sanitizeFilename(names[0]) + "-kubeconfig.yaml"
	}
	return "kubeconfig-export-" + time.Now().Format("20060102-150405") + ".yaml"
}

func defaultExportPath(names []string) string {
	base := strings.TrimSuffix(SuggestedExportName(names), ".yaml")
	home, err := os.UserHomeDir()
	if err != nil {
		return base + ".yaml"
	}
	path := filepath.Join(home, "Downloads", base+".yaml")
	if _, err := os.Stat(path); err == nil {
		path = filepath.Join(home, "Downloads",
			fmt.Sprintf("%s-%s.yaml", base, time.Now().Format("150405")))
	}
	return path
}

var unsafeFilenameChars = regexp.MustCompile(`[^\w.-]+`)

func sanitizeFilename(name string) string {
	name = unsafeFilenameChars.ReplaceAllString(name, "-")
	return strings.Trim(name, "-.")
}

// ReadRaw returns the raw YAML content of the managed file.
func (m *Manager) ReadRaw() (string, error) {
	data, err := os.ReadFile(m.Path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("读取 %s 失败: %w", m.Path, err)
	}
	return string(data), nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
