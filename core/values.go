package core

import (
	"crypto/rand"
	"encoding/base64"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/spf13/viper"
)

// ElementInSlice checks if an element is in an array of type(element), if yes, return the 1st index, else -1.
func ElementInSlice[T comparable](elem T, slice *[]T) int {
	if slice == nil {
		return -1
	}
	return slices.Index(*slice, elem)
}

// GetNewUniqueID generates a new UID (of the form xxxxxxxx) as a string
func GetNewUniqueID() string {
	id, _ := uuid.NewRandom()
	return strings.Split(id.String(), "-")[0]
}

// GetNewPassword generates a new random password or secret key with 256 bits
// of entropy: URL-safe base64 (A-Z a-z 0-9 - _ and one = of padding), which
// needs no quoting in YAML or in a KEY=value .env line.
func GetNewPassword() string {
	length := 32
	b := make([]byte, length)
	rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}

// GetSubHeadings extracts keys loaded into Viper
func GetSubHeadings(yamlConf *viper.Viper, key string) (subheadings []string) {
	for k := range yamlConf.GetStringMapString(key) {
		subheadings = append(subheadings, k)
	}
	return
}

// JoinKey joins keys so as to access them in a viper configuration
func JoinKey(s ...string) (result string) {
	result = strings.Join(s, ".")
	return
}

// ToBool converts string to bool
func ToBool(s string) (value bool) {
	if toLower(s) == "true" {
		value = true
	} else if toLower(s) == "false" {
		value = false
	} else {
		LogFatal(nil, "cannot convert %s to bool", s)
	}
	return
}

// ShellQuoteArg single-quote-wraps s for safe interpolation into a command
// string that will be run through a shell (e.g. a generated crontab line,
// always executed via `/bin/sh -c`, or a remote command sent over `ssh host
// <command>` - unlike this codebase's local exec.Command calls, which are
// argv-only and never shell-parsed, both of those cross a real shell
// boundary and need defensive quoting for every interpolated value.
func ShellQuoteArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
