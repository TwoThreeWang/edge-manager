package node

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net"

	"edge-manager/internal/store"
)

func NewJoin(st store.State, n *store.Node) (store.Join, error) {
	base, _, e := net.ParseCIDR(st.Settings.WGAddress)
	if e != nil {
		return store.Join{}, e
	}
	var private [32]byte
	if _, e = rand.Read(private[:]); e != nil {
		return store.Join{}, e
	}
	private[0] &= 248
	private[31] &= 127
	private[31] |= 64
	key, e := ecdh.X25519().NewPrivateKey(private[:])
	if e != nil {
		return store.Join{}, e
	}
	var psk [32]byte
	if _, e = rand.Read(psk[:]); e != nil {
		return store.Join{}, e
	}
	n.PublicKey = base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())
	n.Token = store.RandomID() + store.RandomID()
	return store.Join{ID: n.ID, Name: n.Name, Token: n.Token, IP: n.TunnelIP, PrivateKey: base64.StdEncoding.EncodeToString(key.Bytes()), ServerKey: st.Settings.PublicKey, Endpoint: st.Settings.Endpoint, ServerURL: st.Settings.SyncURL, ServerIP: base.String(), PSK: base64.StdEncoding.EncodeToString(psk[:])}, nil
}
