package main

import (
	"testing"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/mssql"
	"github.com/Ben-guanzhi/dbcore/mysql"
	"github.com/Ben-guanzhi/dbcore/oracledsn"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
	drvmysql "github.com/go-sql-driver/mysql"
	"github.com/microsoft/go-mssqldb/msdsn"
	"github.com/sijms/go-ora/v2/configurations"
)

// TestAttributionSurvivesDSNAndDriverParse pins the whole wire hop: the
// host's default attribution option (plugindriverConnectParams) arrives in
// ConnSpec.Params, and each engine's DSN builder plus the actual driver
// parser read it back as the client identity the server displays.
func TestAttributionSurvivesDSNAndDriverParse(t *testing.T) {
	s := &server{kind: dbcore.KindMySQL}
	spec, err := s.connSpec(plugindriver.ConnectParams{
		Name: "m", Host: "h", Port: "3306", Options: map[string]string{"connectionAttributes": "program_name:vivastudio"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := drvmysql.ParseDSN(mysql.DSN(spec))
	if err != nil {
		t.Fatalf("mysql parse: %v", err)
	}
	if cfg.ConnectionAttributes != "program_name:vivastudio" {
		t.Fatalf("mysql connection attributes = %q", cfg.ConnectionAttributes)
	}

	s.kind = dbcore.KindMSSQL
	spec, _ = s.connSpec(plugindriver.ConnectParams{
		Name: "s", Host: "h", Port: "1433", Options: map[string]string{"app name": "vivastudio"},
	})
	cfg2, err := msdsn.Parse(mssql.DSN(spec))
	if err != nil {
		t.Fatalf("mssql parse: %v", err)
	}
	if cfg2.AppName != "vivastudio" {
		t.Fatalf("mssql app name = %q", cfg2.AppName)
	}

	s.kind = dbcore.KindOracle
	spec, _ = s.connSpec(plugindriver.ConnectParams{
		Name: "o", Host: "h", Port: "1521", Database: "ORCL", Options: map[string]string{"PROGRAM": "vivastudio"},
	})
	od, err := configurations.ParseConfig(oracledsn.DSN(spec))
	if err != nil {
		t.Fatalf("oracle parse: %v", err)
	}
	if od.ClientInfo.ProgramName != "vivastudio" {
		t.Fatalf("oracle program = %q", od.ClientInfo.ProgramName)
	}
}
