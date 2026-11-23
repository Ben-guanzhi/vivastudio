package main

// sslcert_test.go — the client-certificate trio travels from the profile to
// the kernel ConnSpec: specFor fills the built-in path, and the plugin host
// bridges sslcert/sslkey/sslrootcert through the Options map that the plugin
// lifts back into ConnSpec.ClientCert/ClientKey/RootCert.

import "testing"

func TestSpecForCarriesClientCertificates(t *testing.T) {
	p := connProfile{
		Name:    "secure",
		Kind:    "postgresql",
		SSLCert: "C:\\certs\\client.pem",
		SSLKey:  "C:\\certs\\key.pem",
		SSLRoot: "C:\\certs\\root.pem",
	}
	spec := specFor(p, "pw")
	if spec.ClientCert != p.SSLCert {
		t.Fatalf("ClientCert = %q, want %q", spec.ClientCert, p.SSLCert)
	}
	if spec.ClientKey != p.SSLKey {
		t.Fatalf("ClientKey = %q, want %q", spec.ClientKey, p.SSLKey)
	}
	if spec.RootCert != p.SSLRoot {
		t.Fatalf("RootCert = %q, want %q", spec.RootCert, p.SSLRoot)
	}
}

func TestPluginParamsCarryClientCertificates(t *testing.T) {
	p := connProfile{
		Name:    "pg",
		Kind:    "postgresql",
		Host:    "db.local",
		Port:    5432,
		User:    "u",
		SSLCert: "/certs/c.pem",
		SSLKey:  "/certs/k.pem",
		SSLRoot: "/certs/r.pem",
	}
	params := plugindriverConnectParams(p, "pw")
	if params.Options["sslcert"] != p.SSLCert {
		t.Fatalf("sslcert = %q, want %q", params.Options["sslcert"], p.SSLCert)
	}
	if params.Options["sslkey"] != p.SSLKey {
		t.Fatalf("sslkey = %q, want %q", params.Options["sslkey"], p.SSLKey)
	}
	if params.Options["sslrootcert"] != p.SSLRoot {
		t.Fatalf("sslrootcert = %q, want %q", params.Options["sslrootcert"], p.SSLRoot)
	}
	// An absent trio must not fabricate empty options (a plugin might treat
	// "" as "use a file named .pem").
	empty := connProfile{Name: "plain", Kind: "mysql", Host: "h"}
	ep := plugindriverConnectParams(empty, "")
	if _, ok := ep.Options["sslcert"]; ok {
		t.Fatal("an empty profile fabricated an sslcert option")
	}
}
