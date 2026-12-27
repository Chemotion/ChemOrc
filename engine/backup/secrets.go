package backup

import (
	"bufio"
	"os"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"go.yaml.in/yaml/v3"
)

// Keys of a snapshot set's secrets file (SnapshotSecretsSuffix): the eln
// environment's own names, and the converter's SECRET_KEY under its own key.
const (
	SecretKeyBase      = "SECRET_KEY_BASE"
	SecretOTPKey       = "OTP_SECRET_KEY"
	SecretConverterKey = "CONVERTER_SECRET_KEY"
)

// keyOf is where keys holds the secret a secrets file calls name; nil when
// it is none of them.
func keyOf(keys *compose.InstanceKeys, name string) *string {
	switch name {
	case SecretKeyBase:
		return &keys.SecretKeyBase
	case SecretOTPKey:
		return &keys.OTPSecretKey
	case SecretConverterKey:
		return &keys.ConverterSecret
	}
	return nil
}

// InstanceSecrets reads the keys an instance's database depends on from its
// compose override (compose.orc.yml; docker-compose.cli.yml for an
// instance made by the 0.2 line): SECRET_KEY_BASE and OTP_SECRET_KEY of the
// eln service and the converter's SECRET_KEY. OTP_SECRET_KEY encrypts every
// user's 2FA secret in the database: an ELN started with another key wipes
// them (ELN 4.0.2, app/models/user.rb) and so silently turns 2FA off for
// everyone. Keys not found are left out.
func InstanceSecrets(givenName string) (map[string]string, error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return nil, core.ToError("instance name is invalid")
	}
	secrets := map[string]string{}
	for _, file := range []string{core.OrcComposeFilename, "docker-compose.cli.yml"} {
		path := core.WorkPath(core.InstancesWord, name, file)
		if !core.ExistingFile(path) {
			continue
		}
		doc, err := core.ReadYamlNode(path)
		if err != nil {
			return nil, core.ToError("could not read %s: %w", path, err)
		}
		if len(doc.Content) == 0 {
			continue
		}
		services := core.FindMapValue(doc.Content[0], "services")
		for k, v := range environmentOf(core.FindMapValue(services, core.PrimaryService)) {
			if k == SecretKeyBase || k == SecretOTPKey {
				secrets[k] = v
			}
		}
		if v, ok := environmentOf(core.FindMapValue(services, "converter"))["SECRET_KEY"]; ok {
			secrets[SecretConverterKey] = v
		}
		if len(secrets) > 0 {
			break
		}
	}
	return secrets, nil
}

// environmentOf reads a compose service's environment, in list
// ("KEY=value") or map form.
func environmentOf(service *yaml.Node) map[string]string {
	env := map[string]string{}
	node := core.FindMapValue(service, "environment")
	if node == nil {
		return env
	}
	switch node.Kind {
	case yaml.SequenceNode:
		for _, item := range node.Content {
			if k, v, ok := strings.Cut(item.Value, "="); ok {
				env[k] = v
			}
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			env[node.Content[i].Value] = node.Content[i+1].Value
		}
	}
	return env
}

// WriteSecretsFile writes secrets as KEY=value lines to a new file path
// (it must not exist), readable only by the current user.
func WriteSecretsFile(path string, secrets map[string]string) error {
	keys := make([]string, 0, len(secrets))
	for k := range secrets {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	b.WriteString("# chemOrc: the keys of this snapshot's database. Keep this file private.\n")
	for _, k := range keys {
		b.WriteString(k + "=" + secrets[k] + "\n")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, core.SnapshotFileMode)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(b.String()); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return os.Chmod(path, core.SnapshotFileMode)
}

// LoadBackupSecrets reads a snapshot set's secrets file.
func LoadBackupSecrets(path string) (map[string]string, error) {
	f, err := OpenSetFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	secrets := map[string]string{}
	scanner := bufio.NewScanner(f)
	for number := 1; scanner.Scan(); number++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			// the line is not shown: it can be a part of a key
			return nil, core.ToError("%s: line %d is not a KEY=value line", path, number)
		}
		if keyOf(&compose.InstanceKeys{}, k) != nil {
			secrets[k] = v
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return secrets, nil
}

// SecretsPathForDump is the file in which a snapshot set keeps the secrets
// that belong to its database dump (SnapshotSecretsSuffix), plain or
// encrypted; "" when it has none.
func SecretsPathForDump(dbPath string) string {
	return SetFileFor(dbPath, core.SnapshotSecretsSuffix)
}

// ApplyBackupSecrets puts the secrets into keys, without replacing a key a
// caller has already set there.
func ApplyBackupSecrets(keys *compose.InstanceKeys, secrets map[string]string) {
	for name, v := range secrets {
		if key := keyOf(keys, name); key != nil && *key == "" {
			*key = v
		}
	}
}
