package core

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Redacted is what replaces a secret.
const Redacted = "<redacted>"

// secretName matches the names (YAML keys, environment variables, JSON
// fields) whose value is a secret: RedactSecrets' names, and the key-like
// ones a configuration holds (installation.key, *_KEY, SECRET_KEY_BASE).
var secretName = regexp.MustCompile(`(?i)(password|passwd|secret|token|api[_-]?key|private[_-]?key|credential|^key$|_key$|^seed$|(?:^|[_.-])sas(?:$|[_.-]))`)

// secretJSONField matches a JSON string field whose name says it holds a
// secret, e.g. "resticpassword":"…" in a log line.
var secretJSONField = regexp.MustCompile(`(?i)("[A-Z0-9_.-]*(?:password|passwd|secret|token|api[_-]?key|private[_-]?key|credential|[_.-]key|authorization|(?:[_.-]|\b)sas(?:[_.-]|\b))[A-Z0-9_.-]*"\s*:\s*)"(?:[^"\\]|\\.)*"`)

// IsSecretName reports whether a key, variable or field called name holds a
// secret.
func IsSecretName(name string) bool { return secretName.MatchString(name) }

// RedactText removes what looks like a secret from free text — a log, a
// command's output, a config file that isn't YAML: name=value pairs, JSON
// fields named like a secret and URL passwords (RedactSecrets).
func RedactText(text string) string {
	return RedactSecrets(text)
}

// RedactYAML is a YAML document (chem_orc.yml, a compose file, the output of
// `docker compose config`) with every value under a secret-named key
// replaced by Redacted, whole sections included, and RedactText applied to
// every other value ("KEY=value" list items, URLs with a password). Text
// that isn't YAML gets RedactText line by line.
func RedactYAML(content []byte) []byte {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil || len(doc.Content) == 0 {
		return []byte(RedactText(string(content)))
	}
	redactYAMLNode(&doc, false)
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return []byte(RedactText(string(content)))
	}
	_ = enc.Close()
	return out.Bytes()
}

func redactYAMLNode(node *yaml.Node, secret bool) {
	switch node.Kind {
	case yaml.ScalarNode:
		if secret {
			if node.Value != "" {
				node.Value, node.Style, node.Tag = Redacted, 0, "!!str"
			}
			return
		}
		if redacted := RedactText(node.Value); redacted != node.Value {
			node.Value, node.Style, node.Tag = redacted, 0, "!!str"
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			redactYAMLNode(node.Content[i+1], secret || IsSecretName(node.Content[i].Value))
		}
	case yaml.DocumentNode, yaml.SequenceNode:
		for _, child := range node.Content {
			redactYAMLNode(child, secret)
		}
	case yaml.AliasNode:
		// the anchor it points to is redacted where it is defined
	}
}

// IsSecretFile reports whether the file at path holds one of chemOrc's own
// backup credentials, which the file explorers never show: the credentials
// file, a snapshot's secrets, a backup key. The ELN's
// own configuration files (a pulled-in .env, database.yml) are shown as they
// are: they are the admin's to read and edit there.
func IsSecretFile(path string) bool {
	slash := strings.ToLower(filepath.ToSlash(path))
	base := slash[strings.LastIndex(slash, "/")+1:]
	switch {
	case base == strings.ToLower(CredentialsFilename):
		return true
	case strings.HasSuffix(base, SnapshotSecretsSuffix):
		return true
	case strings.HasSuffix(base, strings.ToLower(BackupKeyFileSuffix)):
		return true
	}
	return false
}

// SecretFileHint is how to see a secret file (IsSecretFile) of the work
// folder in a terminal: the file explorers never show its content.
func SecretFileHint(relPath string) string {
	abs := WorkPath(filepath.Clean(relPath))
	if filepath.Clean(relPath) == CredentialsFilename {
		return ToSprintf("This file holds what opens the backups, which the file explorers never show. To keep a copy, run `%s system maintain credentials copy --output <file>`; to see it, run this in a terminal on this machine: cat %s",
			CommandForCLI, ShellQuoteArg(abs))
	}
	return ToSprintf("This file holds a backup credential, which the file explorers never show. To see it, run this in a terminal on this machine: cat %s", ShellQuoteArg(abs))
}
