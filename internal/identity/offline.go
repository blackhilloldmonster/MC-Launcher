// Package identity implements the offline player identity required by FR-13.
package identity

import (
	"crypto/md5"
	"fmt"
	"regexp"
	"strings"
)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_]{3,16}$`)

// ValidateName enforces the 3-16 character offline name rule.
func ValidateName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("角色名需为 3-16 位字母、数字或下划线")
	}
	return nil
}

// UUID derives the Java-style name-based UUID (version 3) from
// "OfflinePlayer:" + name. The returned value contains hyphens.
func UUID(name string) (string, error) {
	if err := ValidateName(name); err != nil {
		return "", err
	}
	sum := md5.Sum([]byte("OfflinePlayer:" + name))
	b := sum[:]
	b[6] = (b[6] & 0x0f) | 0x30 // version 3
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// UUIDNoDashes returns the auth_uuid form expected by the game arguments.
func UUIDNoDashes(name string) (string, error) {
	id, err := UUID(name)
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(id, "-", ""), nil
}
