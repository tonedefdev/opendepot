package main

import opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"

// ServiceDiscoveryResponse is the JSON body returned at /.well-known/terraform.json.
// It advertises the module and provider registry URLs and, when OIDC is configured,
// the login.v1 block required by the OpenTofu CLI login flow.
type ServiceDiscoveryResponse struct {
	ModulesURL   string       `json:"modules.v1"`
	ProvidersURL string       `json:"providers.v1"`
	AgentsURL    string       `json:"agents.v1"`
	HelmV1       string       `json:"helm.v1,omitempty"`
	OCIV1        string       `json:"oci.v1,omitempty"`
	LoginV1      *LoginV1Info `json:"login.v1,omitempty"`
}

// AgentVersionsResponse is the JSON body returned by the agents.v1 versions endpoint.
type AgentVersionsResponse struct {
	Versions []AgentVersionSummary `json:"versions"`
	// UnavailableCandidates lists candidates that cannot be installed. It is omitted when empty,
	// and servers that predate it never send it, so clients must treat a missing field as "not reported".
	UnavailableCandidates []AgentUnavailableCandidate `json:"unavailableCandidates,omitempty"`
}

// AgentVersionSummary describes a single Skill or Agent Version. Yanked Versions stay listed
// and are skipped by version constraint resolution on the client. Blocked Versions stay listed
// with their Jev block reasons but are never served by the download endpoint.
type AgentVersionSummary struct {
	Version      string   `json:"version"`
	Yanked       bool     `json:"yanked"`
	Blocked      bool     `json:"blocked"`
	BlockReasons []string `json:"blockReasons,omitempty"`
}

// AgentAvailabilityStatus is the availability category of a Skill or Agent candidate or catalog resource.
//   - Available: a catalog resource whose latest installable Version can be downloaded. Never used on a candidate.
//   - Blocked: Jev blocked a versioned candidate. The Version string is set.
//   - Rejected: a terminal decision, such as a branch lifecycle rejection or a non-Jev rejection. The candidate may be unversioned.
//   - Pending: an ordinary in-progress state, such as an unsynced or unassigned branch. It is not a rejection and may become installable.
//   - AssessmentFailed: the candidate could not be synced or assessed for a reason other than a Jev block decision.
type AgentAvailabilityStatus string

const (
	AgentAvailabilityAvailable        AgentAvailabilityStatus = "available"
	AgentAvailabilityBlocked          AgentAvailabilityStatus = "blocked"
	AgentAvailabilityRejected         AgentAvailabilityStatus = "rejected"
	AgentAvailabilityPending          AgentAvailabilityStatus = "pending"
	AgentAvailabilityAssessmentFailed AgentAvailabilityStatus = "assessmentFailed"
)

// AgentUnavailableCandidate describes a Skill or Agent candidate that cannot be installed. It explains
// why a newer candidate is missing. It never makes an artifact downloadable, and the download endpoint
// keeps refusing it.
//
// Safe to expose: the status, the Version or commit identifier, and the sanitized Reasons, which are
// Jev block reasons or branch lifecycle reasons. Never expose artifact URLs, archive content, credentials,
// or raw Kubernetes or internal errors.
type AgentUnavailableCandidate struct {
	// Version is the semantic version of a versioned candidate. It is empty for an unversioned branch candidate.
	Version string `json:"version,omitempty"`
	// Commit is the full commit SHA of an unversioned branch candidate. It is empty when Version is set.
	Commit string `json:"commit,omitempty"`
	// Status is the availability category of this candidate. It is never Available.
	Status AgentAvailabilityStatus `json:"status"`
	// Reasons are short, sanitized diagnostic strings that explain the status.
	Reasons []string `json:"reasons,omitempty"`
}

// AgentCatalogResponse is the JSON body returned by the paginated agents.v1 catalog endpoint.
// It lists only the Skill and Agent resources that the caller can see.
type AgentCatalogResponse struct {
	Items      []AgentCatalogItem `json:"items"`
	TotalCount int                `json:"totalCount"`
	Page       int                `json:"page"`
	PageSize   int                `json:"pageSize"`
}

// AgentCatalogItem summarizes one visible Skill or Agent resource for listing.
//
// Status is Blocked or Rejected when the newest unavailable candidate has that status, even when an older
// version is still installable. Otherwise it is Available when LatestVersion is installable, and it is the
// newest candidate's status when nothing is installable. LatestVersion is the latest installable Version.
// RiskLevel and RiskScore describe LatestVersion only and never a blocked or rejected candidate. When they
// are omitted, the assessment is unknown, not safe.
//
// Description is the author-declared frontmatter description of LatestVersion. It is untrusted text and is
// omitted when LatestVersion is omitted or has no description.
type AgentCatalogItem struct {
	Kind                 string                     `json:"kind"`
	Namespace            string                     `json:"namespace"`
	Name                 string                     `json:"name"`
	Status               AgentAvailabilityStatus    `json:"status"`
	LatestVersion        string                     `json:"latestVersion,omitempty"`
	RiskLevel            string                     `json:"riskLevel,omitempty"`
	RiskScore            *float64                   `json:"riskScore,omitempty"`
	UnavailableCandidate *AgentUnavailableCandidate `json:"unavailableCandidate,omitempty"`
	Description          string                     `json:"description,omitempty"`
	SourceType           string                     `json:"sourceType,omitempty"`
	Transport            string                     `json:"transport,omitempty"`
	Runnable             *bool                      `json:"runnable,omitempty"`
}

// AgentDownloadResponse is the JSON body returned by the agents.v1 download endpoint.
type AgentDownloadResponse struct {
	Protocols           []string                         `json:"protocols"`
	Kind                string                           `json:"kind"`
	Name                string                           `json:"name"`
	Version             string                           `json:"version"`
	Yanked              bool                             `json:"yanked"`
	Filename            string                           `json:"filename"`
	DownloadURL         string                           `json:"download_url"`
	Shasum              string                           `json:"shasum"`
	ShasumsURL          string                           `json:"shasums_url"`
	ShasumsSignatureURL string                           `json:"shasums_signature_url"`
	SigningKeys         *ProviderSigningKeys             `json:"signing_keys"`
	Assessment          *opendepotv1alpha1.JevAssessment `json:"assessment,omitempty"`
}

// AgentImageDownloadResponse is the JSON body returned by the agents.v1 download endpoint for an Image MCPServer.
// It carries the OCI reference and digest instead of the archive fields.
type AgentImageDownloadResponse struct {
	Protocols    []string                         `json:"protocols"`
	Kind         string                           `json:"kind"`
	Name         string                           `json:"name"`
	Version      string                           `json:"version"`
	Yanked       bool                             `json:"yanked"`
	OCIReference string                           `json:"ociReference"`
	OCIDigest    string                           `json:"ociDigest"`
	Assessment   *opendepotv1alpha1.JevAssessment `json:"assessment,omitempty"`
}

// LoginV1Info carries the OIDC authorization endpoints advertised to tofu CLI
// clients via the service-discovery document. When OIDC is not enabled this
// field is nil and omitted from the JSON response, preserving existing behaviour.
type LoginV1Info struct {
	Client     string   `json:"client"`
	GrantTypes []string `json:"grant_types"`
	Authz      string   `json:"authz"`
	Token      string   `json:"token"`
	Scopes     []string `json:"scopes"`
	Ports      []int    `json:"ports"`
}

// ModuleVersionsResponse is the JSON body returned by the module versions endpoint.
type ModuleVersionsResponse struct {
	Modules []ModuleVersions `json:"modules"`
}

// ModuleVersions holds the list of available versions for a single module.
type ModuleVersions struct {
	Versions []opendepotv1alpha1.ModuleVersion `json:"versions"`
}

// ProviderVersionsResponse is the JSON body returned by the provider versions endpoint.
type ProviderVersionsResponse struct {
	Versions []ProviderVersionDetails `json:"versions"`
}

// ProviderVersionDetails describes a single published provider version, including its
// supported protocols and target platforms.
type ProviderVersionDetails struct {
	Version   string             `json:"version"`
	Protocols []string           `json:"protocols,omitempty"`
	Platforms []ProviderPlatform `json:"platforms,omitempty"`
}

// ProviderPlatform represents an OS/architecture combination for a provider binary.
type ProviderPlatform struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

// ProviderMirrorVersionsResponse is the version index returned by the
// OpenTofu Provider Network Mirror Protocol.
type ProviderMirrorVersionsResponse struct {
	Versions map[string]struct{} `json:"versions"`
}

// ProviderMirrorArchivesResponse lists the available installation packages for
// one provider version, keyed by target platform.
type ProviderMirrorArchivesResponse struct {
	Archives map[string]ProviderMirrorArchive `json:"archives"`
}

// ProviderMirrorArchive describes one provider package available from the mirror.
type ProviderMirrorArchive struct {
	URL    string   `json:"url"`
	Hashes []string `json:"hashes,omitempty"`
}

// ProviderPackageMetadataResponse is the JSON body returned by the provider package
// metadata endpoint. It provides download, checksum, and signing-key details consumed
// by the OpenTofu provider installer.
type ProviderPackageMetadataResponse struct {
	Protocols           []string            `json:"protocols"`
	OS                  string              `json:"os"`
	Arch                string              `json:"arch"`
	Filename            string              `json:"filename"`
	DownloadURL         string              `json:"download_url"`
	SHASumsURL          string              `json:"shasums_url"`
	SHASumsSignatureURL string              `json:"shasums_signature_url"`
	SHASum              string              `json:"shasum"`
	SigningKeys         ProviderSigningKeys `json:"signing_keys"`
}

// ProviderSigningKeys wraps the list of GPG public keys used to verify provider binaries.
type ProviderSigningKeys struct {
	GPGPublicKeys []ProviderSigningKey `json:"gpg_public_keys"`
}

// ProviderSigningKey represents a single GPG public key used for provider signature verification.
type ProviderSigningKey struct {
	KeyID      string `json:"key_id"`
	ASCIIArmor string `json:"ascii_armor"`
	SourceURL  string `json:"source_url,omitempty"`
}

// BrowseScanCounts holds compact per-severity finding counts for UI card icons.
// The per-severity counters cover only findings that are actively blocking; findings a
// ScanPolicy has exempted are tallied separately in Exempted so that an accepted risk
// never inflates a resource's apparent severity.
type BrowseScanCounts struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
	Unknown  int `json:"unknown"`
	Exempted int `json:"exempted"`
}

// BrowseResource is a card-ready summary of a Module or Provider resource.
type BrowseResource struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// LatestVersion is the most recent version string, if any.
	LatestVersion string `json:"latestVersion,omitempty"`
	Synced        bool   `json:"synced"`
	SyncStatus    string `json:"syncStatus,omitempty"`
	// HasUnsyncedVersions is true when at least one Version resource for this
	// Module or Provider has Synced == false or a SyncStatus containing "failed"
	// or "error" (case-insensitive).
	HasUnsyncedVersions bool `json:"hasUnsyncedVersions,omitempty"`
	// Module-specific fields.
	Provider string `json:"provider,omitempty"`
	RepoURL  string `json:"repoUrl,omitempty"`
	// Skill and Agent source fields. SourceRef is only set when the source tracks a branch.
	SourceRef    string `json:"sourceRef,omitempty"`
	SourceCommit string `json:"sourceCommit,omitempty"`
	SourcePath   string `json:"sourcePath,omitempty"`
	// JevRiskLevel is the Jev risk level of the latest Skill or Agent Version, when it has been assessed.
	JevRiskLevel string `json:"jevRiskLevel,omitempty"`
	// Blocked reports that Jev blocked the latest Skill or Agent Version, so the card shows a "Blocked by Jev" status.
	Blocked bool `json:"blocked,omitempty"`
	// BlockReasons explains why Jev blocked the latest Skill or Agent Version.
	BlockReasons []string `json:"blockReasons,omitempty"`
	// Provider-specific fields.
	ProviderNamespace string             `json:"providerNamespace,omitempty"`
	UpstreamRegistry  string             `json:"upstreamRegistry,omitempty"`
	Platforms         []ProviderPlatform `json:"platforms,omitempty"`
	// OCIArtifact and MCPServer usage fields. ArtifactType and SourceType are the spec kinds, Digest and
	// SignatureVerified and TagDrift come from the latest OCIArtifact Version, and HelmChart and OCIScan are its
	// chart metadata and scan result.
	ArtifactType      string                               `json:"artifactType,omitempty"`
	Digest            string                               `json:"digest,omitempty"`
	SignatureVerified *bool                                `json:"signatureVerified,omitempty"`
	TagDrift          bool                                 `json:"tagDrift,omitempty"`
	HelmChart         *opendepotv1alpha1.HelmChartMetadata `json:"helmChart,omitempty"`
	OCIScan           *opendepotv1alpha1.SourceScan        `json:"ociScan,omitempty"`
	// MCPServer usage fields. Runnable and PackageDigest come from the latest MCPServer Version.
	SourceType        string   `json:"sourceType,omitempty"`
	Transport         string   `json:"transport,omitempty"`
	Runnable          bool     `json:"runnable,omitempty"`
	PackageDigest     string   `json:"packageDigest,omitempty"`
	ArtifactPlatforms []string `json:"artifactPlatforms,omitempty"`
	// Scan metadata.
	ScanCounts  *BrowseScanCounts `json:"scanCounts,omitempty"`
	LastScanned string            `json:"lastScanned,omitempty"`
	// Public reports whether the namespace and resource are both explicitly public.
	Public bool `json:"public"`
	// Download stats (populated from Prometheus over the configured lookback).
	TotalDownloads   int64  `json:"totalDownloads,omitempty"`
	LastDownloadedAt string `json:"lastDownloadedAt,omitempty"`
	// LastUpdated is the RFC 3339 UTC creation time of the newest Version, or of the resource itself when it has
	// no Versions. It is omitted when unknown.
	LastUpdated string `json:"lastUpdated,omitempty"`
}

// BrowseResourceList is the JSON body returned by the browse resources list endpoint.
type BrowseResourceList struct {
	Items      []BrowseResource `json:"items"`
	TotalCount int              `json:"totalCount"`
	Page       int              `json:"page"`
	PageSize   int              `json:"pageSize"`
}

// BrowseNamespace is a namespace visible to the caller.
type BrowseNamespace struct {
	Name   string `json:"name"`
	Public bool   `json:"public"`
}

// BrowseNamespaceList is the JSON body returned by the browse namespaces endpoint.
type BrowseNamespaceList struct {
	Items []BrowseNamespace `json:"items"`
}

// BrowseVersionSummary summarizes a single version for the detail page.
type BrowseVersionSummary struct {
	Name             string            `json:"name,omitempty"`
	Version          string            `json:"version"`
	Synced           bool              `json:"synced"`
	SyncStatus       string            `json:"syncStatus,omitempty"`
	OS               string            `json:"os,omitempty"`
	Arch             string            `json:"arch,omitempty"`
	ScanCounts       *BrowseScanCounts `json:"scanCounts,omitempty"`
	LastScanned      string            `json:"lastScanned,omitempty"`
	FileName         *string           `json:"fileName,omitempty"`
	Checksum         *string           `json:"checksum,omitempty"`
	DownloadCount    int64             `json:"downloadCount,omitempty"`
	LastDownloadedAt string            `json:"lastDownloadedAt,omitempty"`
	ArchiveSizeBytes *int64            `json:"archiveSizeBytes,omitempty"`
	// SchemaState is the outcome of the most recent Assembly Line provider schema
	// extraction attempt for this version: "Succeeded", "Failed", or empty when no
	// extraction has been attempted (e.g. Assembly Line disabled or a non-matching
	// controller platform). Only populated for provider versions.
	SchemaState string `json:"schemaState,omitempty"`
	// SchemaMessage describes the failure. Only set when SchemaState is "Failed".
	SchemaMessage string `json:"schemaMessage,omitempty"`
	// SchemaAttemptedAt is the RFC3339 timestamp of the most recent extraction attempt.
	SchemaAttemptedAt string `json:"schemaAttemptedAt,omitempty"`
	// Commit is the full commit SHA downloaded for this branch Version.
	Commit string `json:"commit,omitempty"`
	// BranchPhase is the lifecycle phase of this branch Version. Only set for branch Versions.
	BranchPhase string `json:"branchPhase,omitempty"`
	// Blocked is true for a branch Version that Jev blocked or the branch lifecycle rejected
	// before a version was assigned. Such a Version has no Version string and is never served.
	Blocked bool `json:"blocked,omitempty"`
	// BlockReasons explains why the Version was blocked. Only set when Blocked is true.
	BlockReasons []string `json:"blockReasons,omitempty"`
}

// BrowseVersionList is the paginated response for the version listing endpoint.
type BrowseVersionList struct {
	Items         []BrowseVersionSummary `json:"items"`
	TotalCount    int                    `json:"totalCount"`
	Page          int                    `json:"page"`
	PageSize      int                    `json:"pageSize"`
	AvailableOS   []string               `json:"availableOS,omitempty"`
	AvailableArch []string               `json:"availableArch,omitempty"`
}

// BrowseStorageConfig is a display-ready summary of a StorageConfig.
type BrowseStorageConfig struct {
	Backend        string  `json:"backend"`
	Bucket         string  `json:"bucket,omitempty"`
	Region         string  `json:"region,omitempty"`
	Key            *string `json:"key,omitempty"`
	DirectoryPath  *string `json:"directoryPath,omitempty"`
	AccountName    string  `json:"accountName,omitempty"`
	AccountUrl     string  `json:"accountUrl,omitempty"`
	SubscriptionID string  `json:"subscriptionID,omitempty"`
	ResourceGroup  string  `json:"resourceGroup,omitempty"`
	PresignEnabled *bool   `json:"presignEnabled,omitempty"`
	PresignTTL     string  `json:"presignTTL,omitempty"`
}

// BrowseGithubConfig summarises the GitHub client configuration for display.
type BrowseGithubConfig struct {
	UseAuthenticatedClient bool `json:"useAuthenticatedClient"`
}

// BrowseDepotRef links a resource to the Depot that manages it.
type BrowseDepotRef struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// BrowseDepot is a summary of a Depot resource for the depot list endpoint.
type BrowseDepot struct {
	Namespace              string   `json:"namespace"`
	Name                   string   `json:"name"`
	Modules                []string `json:"modules,omitempty"`
	Providers              []string `json:"providers,omitempty"`
	PollingIntervalMinutes *int     `json:"pollingIntervalMinutes,omitempty"`
	StorageBackend         string   `json:"storageBackend,omitempty"`
}

// BrowseDepotList is the JSON body returned by the depot list endpoint.
type BrowseDepotList struct {
	Items []BrowseDepot `json:"items"`
}

// BrowseResourceDetail is the full drill-down payload for a single resource.
type BrowseResourceDetail struct {
	BrowseResource
	// Versions is the list of known versions for this resource.
	Versions []BrowseVersionSummary `json:"versions,omitempty"`
	// SourceScanFindings are the IaC (module) or go.mod (provider) vulnerability findings.
	SourceScanFindings []opendepotv1alpha1.SecurityFinding `json:"sourceScanFindings,omitempty"`
	// BinaryScanFindings are per-artifact (os/arch) provider binary vulnerability findings.
	// Keys are in the form "os/arch".
	BinaryScanFindings  map[string][]opendepotv1alpha1.SecurityFinding `json:"binaryScanFindings,omitempty"`
	StorageConfig       *BrowseStorageConfig                           `json:"storageConfig,omitempty"`
	GithubConfig        *BrowseGithubConfig                            `json:"githubConfig,omitempty"`
	DepotRef            *BrowseDepotRef                                `json:"depotRef,omitempty"`
	RepoOwner           string                                         `json:"repoOwner,omitempty"`
	VersionHistoryLimit *int                                           `json:"versionHistoryLimit,omitempty"`
	VersionConstraints  string                                         `json:"versionConstraints,omitempty"`
	SourceRepository    string                                         `json:"sourceRepository,omitempty"`
	// ReadmeContent is the decoded (plain markdown) README.md content for the module's
	// latest version, if one could be resolved. Only populated for module resources.
	ReadmeContent *string `json:"readmeContent,omitempty"`
	// DefinitionContent is the decoded definition file of the latest Version. Only populated for skill and agent resources.
	DefinitionContent *string `json:"definitionContent,omitempty"`
	// DefinitionFileName is the file name of the definition, such as SKILL.md or AGENT.md.
	DefinitionFileName string `json:"definitionFileName,omitempty"`
	// AgentMetadata is the frontmatter of the latest Version. Only populated for skill and agent resources.
	AgentMetadata *opendepotv1alpha1.AgentMetadata `json:"agentMetadata,omitempty"`
	// JevAssessment is the TypeSafe Jev assessment of the latest Version, when Jev ran for it.
	// Only populated for skill and agent resources.
	JevAssessment *opendepotv1alpha1.JevAssessment `json:"jevAssessment,omitempty"`
	// JevExemptionGovernance reports which ScanPolicy governs the Version of JevAssessment and how its jevExemptions
	// match. The policy names are omitted for OIDC callers, which browse cannot authorize against ScanPolicies.
	JevExemptionGovernance *opendepotv1alpha1.JevExemptionGovernance `json:"jevExemptionGovernance,omitempty"`
	// JevUnblock is the server-computed unblock state of the latest Version. The policy names are omitted for OIDC
	// callers, and NamesHidden is set. The state is computed before the names are withheld.
	JevUnblock *opendepotv1alpha1.JevUnblock `json:"jevUnblock,omitempty"`
	// JevThresholds are the JevPolicy thresholds configured on the skill or agent, when set.
	JevThresholds *opendepotv1alpha1.JevPolicy `json:"jevThresholds,omitempty"`
}

// BrowseScanFindings is the JSON body returned by the scan-findings endpoint.
type BrowseScanFindings struct {
	// SourceScanFindings are the IaC (module) or go.mod (provider) vulnerability findings.
	SourceScanFindings []opendepotv1alpha1.SecurityFinding `json:"sourceScanFindings,omitempty"`
	// BinaryScanFindings are per-artifact (os/arch) provider binary vulnerability findings.
	// Keys are in the form "os/arch".
	BinaryScanFindings map[string][]opendepotv1alpha1.SecurityFinding `json:"binaryScanFindings,omitempty"`
	// SelectedVersion is the provider/module version whose source scan findings are returned.
	SelectedVersion string `json:"selectedVersion,omitempty"`
	// ScannedVersions is the list of provider versions that have source scan results available,
	// sorted descending by semver. Used by the UI to populate the version selector dropdown.
	ScannedVersions []string `json:"scannedVersions,omitempty"`
	// BinaryVersions is the list of semver values that have binary scan results available,
	// sorted descending. Used by the UI to populate the binary version selector dropdown.
	BinaryVersions []string `json:"binaryVersions,omitempty"`
}

// BrowseGraphDepot is a depot node in the depots relationship graph.
type BrowseGraphDepot struct {
	ID                     string   `json:"id"`
	Namespace              string   `json:"namespace"`
	Name                   string   `json:"name"`
	StorageBackend         string   `json:"storageBackend,omitempty"`
	PollingIntervalMinutes *int     `json:"pollingIntervalMinutes,omitempty"`
	ManagedModuleNames     []string `json:"managedModuleNames,omitempty"`
	ManagedProviderNames   []string `json:"managedProviderNames,omitempty"`
	ManagedSkillNames      []string `json:"managedSkillNames,omitempty"`
	ManagedAgentNames      []string `json:"managedAgentNames,omitempty"`
}

// BrowseGraphModule is a module node in the depots relationship graph.
type BrowseGraphModule struct {
	ID            string            `json:"id"`
	Namespace     string            `json:"namespace"`
	Name          string            `json:"name"`
	Provider      string            `json:"provider,omitempty"`
	Synced        bool              `json:"synced"`
	SyncStatus    string            `json:"syncStatus,omitempty"`
	RepoURL       string            `json:"repoURL,omitempty"`
	LatestVersion string            `json:"latestVersion,omitempty"`
	DepotID       string            `json:"depotID,omitempty"`
	ScanCounts    *BrowseScanCounts `json:"scanCounts,omitempty"`
}

// BrowseGraphProvider is a provider node in the depots relationship graph.
type BrowseGraphProvider struct {
	ID                string `json:"id"`
	Namespace         string `json:"namespace"`
	Name              string `json:"name"`
	ProviderNamespace string `json:"providerNamespace,omitempty"`
	UpstreamRegistry  string `json:"upstreamRegistry,omitempty"`
	Synced            bool   `json:"synced"`
}

// BrowseGraphAgent is a skill or agent node in the depots relationship graph.
// Kind is "skill" or "agent".
type BrowseGraphAgent struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Namespace     string `json:"namespace"`
	Name          string `json:"name"`
	Synced        bool   `json:"synced"`
	SyncStatus    string `json:"syncStatus,omitempty"`
	LatestVersion string `json:"latestVersion,omitempty"`
}

// BrowseGraphEdge is a directed edge in the depots relationship graph.
// Source and Target are node IDs.
type BrowseGraphEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
}

// BrowseGraphSummary contains aggregate counts for the graph.
type BrowseGraphSummary struct {
	TotalDepots    int `json:"totalDepots"`
	TotalModules   int `json:"totalModules"`
	TotalProviders int `json:"totalProviders"`
	TotalSkills    int `json:"totalSkills"`
	TotalAgents    int `json:"totalAgents"`
}

// BrowseDepotGraph is the full graph payload for the depot relationship view.
type BrowseDepotGraph struct {
	Depots      []BrowseGraphDepot    `json:"depots"`
	Modules     []BrowseGraphModule   `json:"modules"`
	Providers   []BrowseGraphProvider `json:"providers"`
	Skills      []BrowseGraphAgent    `json:"skills"`
	Agents      []BrowseGraphAgent    `json:"agents"`
	Edges       []BrowseGraphEdge     `json:"edges"`
	Summary     BrowseGraphSummary    `json:"summary"`
	GeneratedAt string                `json:"generatedAt"`
}

// BrowseStats is the aggregate stats payload returned by the stats endpoint.
type BrowseStats struct {
	TotalModules        int                  `json:"totalModules"`
	ModulesSynced       int                  `json:"modulesSynced"`
	TotalProviders      int                  `json:"totalProviders"`
	ProvidersSynced     int                  `json:"providersSynced"`
	TotalSkills         int                  `json:"totalSkills"`
	SkillsSynced        int                  `json:"skillsSynced"`
	TotalAgents         int                  `json:"totalAgents"`
	AgentsSynced        int                  `json:"agentsSynced"`
	TotalVersions       int                  `json:"totalVersions"`
	VersionsSynced      int                  `json:"versionsSynced"`
	TotalStorageBytes   int64                `json:"totalStorageBytes"`
	TotalDownloads      int64                `json:"totalDownloads"`
	DownloadWindow      string               `json:"downloadWindow"`
	SyncHealth          SyncHealthStats      `json:"syncHealth"`
	SecurityPosture     SecurityPostureStats `json:"securityPosture"`
	Jev                 JevStats             `json:"jev"`
	StorageDistribution []StorageBackendStat `json:"storageDistribution"`
	MostDownloaded      MostDownloadedStats  `json:"mostDownloaded"`
}

// JevStats aggregates the Jev assessments recorded on visible Versions. AssessedVersions counts Versions
// that have a jevAssessment. InputTokens sums across every assessed Version, including failed and blocked
// ones, because Jev bills every call that returns usage.
type JevStats struct {
	AssessedVersions    int               `json:"assessedVersions"`
	BlockedVersions     int               `json:"blockedVersions"`
	NeedsReviewVersions int               `json:"needsReviewVersions"`
	ExemptedVersions    int               `json:"exemptedVersions"`
	FailedVersions      int               `json:"failedVersions"`
	AssessedChunks      int64             `json:"assessedChunks"`
	InputTokens         int64             `json:"inputTokens"`
	RiskLevels          JevRiskLevelStats `json:"riskLevels"`
}

// JevRiskLevelStats counts assessed Versions that Jev scored, by the overall risk level it assigned.
type JevRiskLevelStats struct {
	Minimal  int `json:"minimal"`
	Low      int `json:"low"`
	Moderate int `json:"moderate"`
	High     int `json:"high"`
	Critical int `json:"critical"`
}

// MostDownloadedStats ranks the most downloaded resources separately for each kind.
type MostDownloadedStats struct {
	Modules   []PopularResource `json:"modules"`
	Providers []PopularResource `json:"providers"`
	Skills    []PopularResource `json:"skills"`
	Agents    []PopularResource `json:"agents"`
}

// SyncHealthStats breaks down version sync health.
type SyncHealthStats struct {
	SyncedVersions   int `json:"syncedVersions"`
	UnsyncedVersions int `json:"unsyncedVersions"`
	FailedVersions   int `json:"failedVersions"`
}

// SecurityPostureStats aggregates severity counts across all scan findings.
// The per-severity counters cover only actively blocking findings; findings a ScanPolicy
// has exempted are tallied in Exempted and excluded from TotalAffectedResources.
type SecurityPostureStats struct {
	Critical               int `json:"critical"`
	High                   int `json:"high"`
	Medium                 int `json:"medium"`
	Low                    int `json:"low"`
	Unknown                int `json:"unknown"`
	Exempted               int `json:"exempted"`
	TotalAffectedResources int `json:"totalAffectedResources"`
}

// StorageBackendStat counts how many resources use a given storage backend.
type StorageBackendStat struct {
	Backend string `json:"backend"`
	Count   int    `json:"count"`
}

// PopularResource represents a resource version ranked by download count.
type PopularResource struct {
	Namespace        string `json:"namespace"`
	Kind             string `json:"kind"`
	Name             string `json:"name"`
	Version          string `json:"version"`
	DownloadCount    int64  `json:"downloadCount"`
	LastDownloadedAt string `json:"lastDownloadedAt,omitempty"`
}
