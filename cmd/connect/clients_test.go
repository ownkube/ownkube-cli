package connect

import (
	"reflect"
	"testing"

	"github.com/ownkube/okctl/internal/api"
)

func TestEngineOf(t *testing.T) {
	db := api.ConnectionInfoResourceTypeDatabase
	cache := api.ConnectionInfoResourceTypeCache
	cases := []struct {
		name string
		info api.ConnectionInfo
		want engine
	}{
		{"postgres", api.ConnectionInfo{ResourceType: db, Engine: api.ConnectionInfoEnginePostgres}, enginePostgres},
		{"mysql", api.ConnectionInfo{ResourceType: db, Engine: api.ConnectionInfoEngineMysql}, engineMySQL},
		{"mongodb", api.ConnectionInfo{ResourceType: db, Engine: api.ConnectionInfoEngineMongodb}, engineMongoDB},
		{"unset", api.ConnectionInfo{ResourceType: db}, enginePostgres},
		{"valkey", api.ConnectionInfo{ResourceType: cache, Engine: api.ConnectionInfoEngineValkey}, engineCache},
		{"redis", api.ConnectionInfo{ResourceType: cache, Engine: api.ConnectionInfoEngineRedis}, engineCache},
	}
	for _, c := range cases {
		if got := engineOf(&c.info); got != c.want {
			t.Errorf("%s: engineOf = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLocalURI(t *testing.T) {
	info := &api.ConnectionInfo{Username: "app", Password: "p@ss", Database: "app"}
	cases := map[engine]string{
		enginePostgres: "postgresql://app:p%40ss@127.0.0.1:15432/app?sslmode=disable",
		engineMySQL:    "mysql://app:p%40ss@127.0.0.1:15432/app?ssl-mode=REQUIRED",
		engineMongoDB:  "mongodb://app:p%40ss@127.0.0.1:15432/app?authSource=admin&directConnection=true",
	}
	for eng, want := range cases {
		if got := localURI(info, eng, 15432); got != want {
			t.Errorf("%s: localURI = %q, want %q", eng, got, want)
		}
	}
}

func TestMySQLArgs(t *testing.T) {
	// The public login on Ownkube Compute carries an "@", URL-encoded.
	argv, env, err := mysqlArgs("mysql://app%40db-abc:s3cret@db-abc.example.com:3306/app?ssl-mode=REQUIRED")
	if err != nil {
		t.Fatal(err)
	}
	wantArgv := []string{"--host", "db-abc.example.com", "--port", "3306", "--user", "app@db-abc", "--ssl-mode=REQUIRED", "--database", "app"}
	if !reflect.DeepEqual(argv, wantArgv) {
		t.Errorf("argv = %q, want %q", argv, wantArgv)
	}
	if !reflect.DeepEqual(env, []string{"MYSQL_PWD=s3cret"}) {
		t.Errorf("env = %q", env)
	}
}
