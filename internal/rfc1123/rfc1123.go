// Package rfc1123 validates DNS label names per RFC 1123, matching the
// upstream com.databricks.caching.util.Rfc1123 helper.
package rfc1123

import (
	"errors"
	"regexp"
)

// Regex is the canonical label-validation regex.
const Regex = `^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`

var labelRe = regexp.MustCompile(Regex)

// Validate returns nil iff s matches [Regex].
func Validate(s string) error {
	if !labelRe.MatchString(s) {
		return errors.New("name must match " + Regex)
	}
	return nil
}

// IsValid reports whether s satisfies [Validate].
func IsValid(s string) bool { return labelRe.MatchString(s) }
