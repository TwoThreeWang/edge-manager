package pingap

import (
	"fmt"

	"github.com/pelletier/go-toml/v2"
)

// Keep Pingap's ACME-issued certificates and account across management edits.
// A single TOML file avoids mixing hand-written and canonical directory layouts.
func MergeState(generated, previous []byte) ([]byte, error) {
	var next map[string]any
	if e := toml.Unmarshal(generated, &next); e != nil {
		return nil, fmt.Errorf("generated Pingap TOML: %w", e)
	}
	if len(previous) == 0 {
		return generated, nil
	}
	var old map[string]any
	if e := toml.Unmarshal(previous, &old); e != nil {
		return nil, fmt.Errorf("existing Pingap state is invalid: %w", e)
	}
	if storages, ok := old["storages"]; ok {
		next["storages"] = storages
	}
	nextCertificates, _ := next["certificates"].(map[string]any)
	oldCertificates, _ := old["certificates"].(map[string]any)
	for name, certificate := range nextCertificates {
		newEntry, _ := certificate.(map[string]any)
		oldEntry, _ := oldCertificates[name].(map[string]any)
		if newEntry == nil || oldEntry == nil || newEntry["domains"] != oldEntry["domains"] {
			continue
		}
		for _, key := range []string{"tls_cert", "tls_key", "tls_chain"} {
			if value, ok := oldEntry[key]; ok {
				newEntry[key] = value
			}
		}
	}
	return toml.Marshal(next)
}
