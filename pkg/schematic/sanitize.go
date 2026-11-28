package schematic

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Metadata limits. They match the Schematic CRD bounds.
const (
	maxDisplayNameRunes = 128
	maxDescriptionRunes = 2048
	maxTags             = 16
	maxTagRunes         = 32
)

var (
	dnsLabelPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	hostPattern     = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?(:[0-9]{1,5})?$`)
	tagPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	scriptBlock     = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script\s*>`)
	scriptTag       = regexp.MustCompile(`(?i)</?script\b[^>]*>`)
)

// SanitizeMetadata returns meta with its text sanitized. Control characters and script tags are removed. Line
// breaks are kept only in the description. Values that are still out of bounds after sanitizing are rejected
// rather than truncated.
func SanitizeMetadata(meta BundleMetadata) (BundleMetadata, error) {
	if !dnsLabelPattern.MatchString(meta.Name) {
		return BundleMetadata{}, newError(CodeInvalidMetadata, "metadata.name must be a DNS label")
	}

	if !dnsLabelPattern.MatchString(meta.ExportedFrom.Namespace) {
		return BundleMetadata{}, newError(CodeInvalidMetadata, "exportedFrom.namespace must be a DNS label")
	}

	if !dnsLabelPattern.MatchString(meta.ExportedFrom.Name) {
		return BundleMetadata{}, newError(CodeInvalidMetadata, "exportedFrom.name must be a DNS label")
	}

	if !hostPattern.MatchString(meta.ExportedFrom.Host) {
		return BundleMetadata{}, newError(CodeInvalidMetadata, "exportedFrom.host must be a host name with an optional port")
	}

	if meta.ExportedFrom.Generation < 0 {
		return BundleMetadata{}, newError(CodeInvalidMetadata, "exportedFrom.generation must not be negative")
	}

	displayName := sanitizeText(meta.DisplayName, false)
	if n := utf8.RuneCountInString(displayName); n < 1 || n > maxDisplayNameRunes {
		return BundleMetadata{}, newError(CodeInvalidMetadata, "displayName must be 1 to %d characters", maxDisplayNameRunes)
	}

	description := sanitizeText(meta.Description, true)
	if utf8.RuneCountInString(description) > maxDescriptionRunes {
		return BundleMetadata{}, newError(
			CodeInvalidMetadata, "description must be at most %d characters", maxDescriptionRunes,
		)
	}

	tags, err := sanitizeTags(meta.Tags)
	if err != nil {
		return BundleMetadata{}, err
	}

	meta.DisplayName = displayName
	meta.Description = description
	meta.Tags = tags

	return meta, nil
}

// sanitizeTags sanitizes each tag, drops duplicates, and checks the tag bounds.
func sanitizeTags(tags []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, tag := range tags {
		clean := sanitizeText(tag, false)
		if !tagPattern.MatchString(clean) || utf8.RuneCountInString(clean) > maxTagRunes {
			return nil, newError(CodeInvalidMetadata, "tags must match %s and be at most %d characters", tagPattern, maxTagRunes)
		}

		if seen[clean] {
			continue
		}

		seen[clean] = true
		out = append(out, clean)
	}

	if len(out) > maxTags {
		return nil, newError(CodeInvalidMetadata, "at most %d tags are allowed", maxTags)
	}

	return out, nil
}

// sanitizeText removes control characters, including NUL, and script tags, then trims the result. Line breaks and
// tabs are kept only when keepLineBreaks is true.
func sanitizeText(s string, keepLineBreaks bool) string {
	s = strings.Map(func(r rune) rune {
		if keepLineBreaks && (r == '\n' || r == '\t') {
			return r
		}

		if unicode.IsControl(r) {
			return -1
		}

		return r
	}, s)

	// Repeat until stable so that nested fragments such as <scr<script>ipt> cannot survive.
	for {
		next := scriptTag.ReplaceAllString(scriptBlock.ReplaceAllString(s, ""), "")
		if next == s {
			break
		}

		s = next
	}

	return strings.TrimSpace(s)
}
