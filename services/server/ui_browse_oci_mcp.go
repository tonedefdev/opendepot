package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strings"

	"k8s.io/client-go/kubernetes"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
)

// browseOCIArtifactVisible reports whether a browse caller may see an OCIArtifact card. Visibility follows the
// same rules as isBrowseVisible, with the GroupBinding grant read from OCIArtifactResources.
func browseOCIArtifactVisible(pub, publicOnly, allAccess bool, binding *opendepotv1alpha1.GroupBinding, name string) bool {
	if allAccess || pub {
		return isBrowseVisible(pub, publicOnly, allAccess, binding, "ociartifact", name)
	}

	if binding == nil {
		return false
	}

	for _, pattern := range binding.Spec.OCIArtifactResources {
		matched, err := path.Match(pattern, name)
		if err != nil {
			logger.Error("browse: GroupBinding carries a malformed OCI artifact resource pattern",
				"groupBinding", binding.Name, "pattern", pattern, "error", err)

			continue
		}

		if matched {
			return !publicOnly
		}
	}

	return false
}

// browseListLatestVersions returns, for each parent resource key of the form "<namespace>/<kind>/<name>", the Version
// with the newest creationTimestamp owned by that resource. Only the status of the returned Version is used.
func browseListLatestVersions(cs *kubernetes.Clientset, r *http.Request, kind string) (map[string]opendepotv1alpha1.Version, error) {
	raw, err := cs.RESTClient().
		Get().
		AbsPath("/apis/opendepot.defdev.io/v1alpha1").
		Resource("versions").
		DoRaw(r.Context())
	if err != nil {
		return nil, fmt.Errorf("failed to list versions: %w", err)
	}

	var list opendepotv1alpha1.VersionList
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("failed to unmarshal version list: %w", err)
	}

	latest := make(map[string]opendepotv1alpha1.Version)
	for i := range list.Items {
		v := list.Items[i]
		for _, ref := range v.OwnerReferences {
			if !strings.EqualFold(ref.Kind, kind) {
				continue
			}

			key := v.Namespace + "/" + strings.ToLower(ref.Kind) + "/" + ref.Name
			if current, ok := latest[key]; !ok || v.CreationTimestamp.After(current.CreationTimestamp.Time) {
				latest[key] = v
			}
		}
	}

	return latest, nil
}

// browseCollectOCIArtifacts fetches and filters OCIArtifact resources for the browse endpoint.
func browseCollectOCIArtifacts(
	cs *kubernetes.Clientset, r *http.Request, nsFilter, nsPublic map[string]bool,
	binding *opendepotv1alpha1.GroupBinding, allAccess, publicOnly bool, versionTimes browseVersionTimes,
) ([]BrowseResource, error) {
	raw, err := cs.RESTClient().
		Get().
		AbsPath("/apis/opendepot.defdev.io/v1alpha1").
		Resource("ociartifacts").
		DoRaw(r.Context())
	if err != nil {
		return nil, fmt.Errorf("failed to list ociartifacts: %w", err)
	}

	var list opendepotv1alpha1.OCIArtifactList
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("failed to unmarshal ociartifact list: %w", err)
	}

	latest, err := browseListLatestVersions(cs, r, "OCIArtifact")
	if err != nil {
		return nil, err
	}

	var items []BrowseResource
	for _, o := range list.Items {
		ns := o.Namespace
		if len(nsFilter) > 0 && !nsFilter[ns] {
			continue
		}

		pub := nsPublic[ns] && isPublicResource(o.Labels)
		if !browseOCIArtifactVisible(pub, publicOnly, allAccess, binding, o.Name) {
			continue
		}

		card := ociArtifactToCard(o, pub)
		card.LastUpdated = browseLastUpdated(versionTimes, "ociartifact", ns, o.Name, o.CreationTimestamp)
		if v, ok := latest[ns+"/ociartifact/"+o.Name]; ok {
			applyOCIArtifactVersionUsage(&card, v)
		}

		items = append(items, card)
	}

	return items, nil
}

// browseCollectMCPServers fetches and filters MCPServer resources for the browse endpoint.
func browseCollectMCPServers(
	cs *kubernetes.Clientset, r *http.Request, nsFilter, nsPublic map[string]bool,
	binding *opendepotv1alpha1.GroupBinding, allAccess, publicOnly bool, versionTimes browseVersionTimes,
) ([]BrowseResource, error) {
	raw, err := cs.RESTClient().
		Get().
		AbsPath("/apis/opendepot.defdev.io/v1alpha1").
		Resource("mcpservers").
		DoRaw(r.Context())
	if err != nil {
		return nil, fmt.Errorf("failed to list mcpservers: %w", err)
	}

	var list opendepotv1alpha1.MCPServerList
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("failed to unmarshal mcpserver list: %w", err)
	}

	latest, err := browseListLatestVersions(cs, r, "MCPServer")
	if err != nil {
		return nil, err
	}

	var items []BrowseResource
	for _, m := range list.Items {
		ns := m.Namespace
		if len(nsFilter) > 0 && !nsFilter[ns] {
			continue
		}

		pub := nsPublic[ns] && isPublicResource(m.Labels)
		if !isBrowseVisible(pub, publicOnly, allAccess, binding, agentMCPServerPrefix, m.Name) {
			continue
		}

		card := mcpServerToCard(m, pub)
		card.LastUpdated = browseLastUpdated(versionTimes, agentMCPServerPrefix, ns, m.Name, m.CreationTimestamp)
		if v, ok := latest[ns+"/mcpserver/"+m.Name]; ok {
			applyMCPServerVersionUsage(&card, v)
		}

		items = append(items, card)
	}

	return items, nil
}

// ociArtifactToCard converts an OCIArtifact to a BrowseResource card.
func ociArtifactToCard(o opendepotv1alpha1.OCIArtifact, public bool) BrowseResource {
	return BrowseResource{
		Kind:          "ociartifact",
		Namespace:     o.Namespace,
		Name:          o.Name,
		Synced:        o.Status.Synced,
		SyncStatus:    o.Status.SyncStatus,
		Public:        public,
		LatestVersion: derefString(o.Status.LatestVersion),
		ArtifactType:  o.Spec.OCIArtifactConfig.ArtifactType,
	}
}

// applyOCIArtifactVersionUsage copies the usage metadata of the latest OCIArtifact Version onto its card.
func applyOCIArtifactVersionUsage(card *BrowseResource, v opendepotv1alpha1.Version) {
	if v.Status.OCIManifest != nil {
		card.Digest = v.Status.OCIManifest.Digest
		card.SignatureVerified = v.Status.OCIManifest.SignatureVerified
		card.TagDrift = v.Status.OCIManifest.TagDrift
		card.ArtifactPlatforms = v.Status.OCIManifest.Platforms
	}

	card.HelmChart = v.Status.HelmChart
	card.OCIScan = v.Status.OCIScan
}

// mcpServerToCard converts an MCPServer to a BrowseResource card.
func mcpServerToCard(m opendepotv1alpha1.MCPServer, public bool) BrowseResource {
	return BrowseResource{
		Kind:          agentMCPServerPrefix,
		Namespace:     m.Namespace,
		Name:          m.Name,
		Synced:        m.Status.Synced,
		SyncStatus:    m.Status.SyncStatus,
		Public:        public,
		LatestVersion: derefString(m.Status.LatestVersion),
		SourceType:    m.Spec.MCPServerSourceConfig.Source.Type,
		Transport:     m.Spec.MCPServerSourceConfig.Transport,
	}
}

// applyMCPServerVersionUsage copies the usage metadata of the latest MCPServer Version onto its card.
func applyMCPServerVersionUsage(card *BrowseResource, v opendepotv1alpha1.Version) {
	if v.Status.MCPMetadata == nil {
		return
	}

	if v.Status.MCPMetadata.Transport != "" {
		card.Transport = v.Status.MCPMetadata.Transport
	}

	card.Runnable = v.Status.MCPMetadata.Runnable
	card.ArtifactPlatforms = v.Status.MCPMetadata.Platforms
	card.PackageDigest = v.Status.MCPMetadata.PackageDigest
}
