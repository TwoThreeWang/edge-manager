package node

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"edge-manager/internal/pingap"
	"edge-manager/internal/store"
)

type SyncReport struct {
	ID      string `json:"id"`
	Applied string `json:"applied"`
	Error   string `json:"error"`
}

func ConfigFor(st store.State, id string) pingap.Config {
	v := pingap.Config{Sites: []pingap.ProxySite{}}
	if n, ok := st.Node(id); ok {
		v.NodeLabel = n.Name
	}
	for _, s := range st.Sites {
		if s.OriginUnavailable {
			continue
		}
		assigned := false
		for _, x := range s.Nodes {
			if x == id {
				assigned = true
				break
			}
		}
		if !assigned {
			continue
		}
		ac, _ := st.Account(s.Account)
		v.Sites = append(v.Sites, pingap.ProxySite{ID: s.ID, Domain: s.Domain, Origin: s.Origin, Health: s.Health, GAID: s.GAID, GAPath: s.GAPath, Rate: s.Rate, CachePaths: s.CachePaths, CertToken: ac.ACMEToken, CertGroup: s.Account})
	}
	b, _ := json.Marshal([]any{v.NodeLabel, v.Sites})
	hash := sha256.Sum256(b)
	v.Revision = hex.EncodeToString(hash[:])
	return v
}

func Revision(st store.State, id string) string { return ConfigFor(st, id).Revision }
