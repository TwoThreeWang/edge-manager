package store

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

type Join struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Token      string `json:"token"`
	IP         string `json:"ip"`
	PrivateKey string `json:"private_key"`
	ServerKey  string `json:"server_key"`
	Endpoint   string `json:"endpoint"`
	ServerURL  string `json:"server_url"`
	ServerIP   string `json:"server_ip"`
	PSK        string `json:"psk"`
}

type Account struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Zone      string `json:"zone"`
	Token     string `json:"token,omitempty"`
	ACMEToken string `json:"acme_token,omitempty"`
}

type Node struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	IP            string    `json:"ip"`
	Target        string    `json:"target"`
	DNSAccount    string    `json:"dns_account"`
	TunnelIP      string    `json:"tunnel_ip"`
	PublicKey     string    `json:"public_key,omitempty"`
	Token         string    `json:"token,omitempty"`
	Seen          time.Time `json:"seen"`
	Applied       string    `json:"applied"`
	Error         string    `json:"error,omitempty"`
	Disabled      bool      `json:"disabled"`
	Enrollment    *Join     `json:"enrollment,omitempty"`
	JoinAvailable bool      `json:"join_available,omitempty"`
}

type Site struct {
	ID                string    `json:"id"`
	Domain            string    `json:"domain"`
	Origin            string    `json:"origin"`
	OriginMode        string    `json:"origin_mode,omitempty"`
	OriginKey         string    `json:"origin_key,omitempty"`
	Container         string    `json:"container,omitempty"`
	Network           string    `json:"network,omitempty"`
	OriginUnavailable bool      `json:"origin_unavailable,omitempty"`
	OriginError       string    `json:"origin_error,omitempty"`
	Account           string    `json:"account"`
	Record            string    `json:"record"`
	Tunnel            string    `json:"tunnel"`
	Nodes             []string  `json:"nodes"`
	Preferred         string    `json:"preferred"`
	Health            string    `json:"health"`
	GAID              string    `json:"ga_id"`
	GAPath            string    `json:"ga_path"`
	Mode              string    `json:"mode"`
	Start             string    `json:"start"`
	End               string    `json:"end"`
	Rate              int       `json:"rate"`
	CachePaths        []string  `json:"cache_paths,omitempty"`
	Current           string    `json:"current"`
	Message           string    `json:"message"`
	Latch             string    `json:"latch,omitempty"`
	Updated           time.Time `json:"updated"`
}

type Settings struct {
	Endpoint  string `json:"endpoint"`
	WGAddress string `json:"wg_address"`
	PublicKey string `json:"public_key"`
	Interface string `json:"interface"`
	SyncURL   string `json:"sync_url"`
	Timezone  string `json:"timezone"`
}

type Event struct {
	Time    time.Time `json:"time"`
	Site    string    `json:"site"`
	Message string    `json:"message"`
}

type State struct {
	Settings Settings  `json:"settings"`
	Accounts []Account `json:"accounts"`
	Nodes    []Node    `json:"nodes"`
	Sites    []Site    `json:"sites"`
	Events   []Event   `json:"events"`
}

func (s *State) Event(site, msg string) {
	s.Events = append([]Event{{time.Now(), site, msg}}, s.Events...)
	if len(s.Events) > 200 {
		s.Events = s.Events[:200]
	}
}

func RandomID() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}

func (s State) Account(id string) (Account, bool) {
	for _, a := range s.Accounts {
		if a.ID == id {
			return a, true
		}
	}
	return Account{}, false
}

func (s State) Node(id string) (Node, bool) {
	for _, n := range s.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return Node{}, false
}

func (s State) Site(id string) (Site, bool) {
	for _, n := range s.Sites {
		if n.ID == id {
			return n, true
		}
	}
	return Site{}, false
}

func (s State) Public() State {
	for i := range s.Accounts {
		s.Accounts[i].Token = ""
		s.Accounts[i].ACMEToken = ""
	}
	for i := range s.Nodes {
		s.Nodes[i].Token = ""
		s.Nodes[i].JoinAvailable = s.Nodes[i].Seen.IsZero() && s.Nodes[i].Enrollment != nil && !s.Nodes[i].Disabled
		s.Nodes[i].Enrollment = nil
	}
	return s
}
