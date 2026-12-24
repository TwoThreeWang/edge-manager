package host

import "testing"

func TestServersChanged(t *testing.T) {
	onlyHTTP := []byte("[basic]\nname = \"edge\"\n[servers.http]\naddr = \"0.0.0.0:80\"\n")
	withHTTPS := []byte("[basic]\nname = \"edge\"\n[servers.http]\naddr = \"0.0.0.0:80\"\n[servers.https]\naddr = \"0.0.0.0:443\"\n")
	onlyHTTPSLocChanged := []byte("[basic]\nname = \"edge\"\n[servers.http]\naddr = \"0.0.0.0:80\"\nlocations = [\"a\"]\n")
	sameServersNewLoc := []byte("[basic]\nname = \"edge\"\n[servers.http]\naddr = \"0.0.0.0:80\"\nlocations = [\"b\"]\n")

	if !serversChanged(onlyHTTP, withHTTPS) {
		t.Fatal("adding HTTPS listener must trigger a restart")
	}
	if serversChanged(onlyHTTPSLocChanged, sameServersNewLoc) {
		t.Fatal("listener list change inside existing server must not force restart")
	}
	if serversChanged(nil, withHTTPS) {
		t.Fatal("initial compose up already starts with full config")
	}
}
