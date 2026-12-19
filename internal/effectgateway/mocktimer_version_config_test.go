package effectgateway

import "testing"

const mockTimerConfigVectorRoot = "/Users/k/Developer/_management/workspaces/mock-exam-timer/vector-checkout"

// This JSON was hashed with MockTimer's scripts/deploy-config-digest.mjs
// deployConfigSha256(JSON.parse(raw), mockTimerConfigVectorRoot). The source
// object deliberately lists vars keys out of JSON.stringify order so the vector
// also pins JavaScript array-index key ordering.
const mockTimerConfigVectorRaw = `{
  "name": "mocktimer-members-production",
  "account_id": "a3f7ae5cc3a22033fa53964e935c413a",
  "main": "/Users/k/Developer/_management/workspaces/mock-exam-timer/vector-checkout/workers/src/index.ts",
  "compatibility_date": "2025-01-03",
  "compatibility_flags": [
    "nodejs_compat"
  ],
  "workers_dev": false,
  "triggers": {
    "crons": [
      "5 15 * * *",
      "10 0 * * *"
    ]
  },
  "services": [
    {
      "binding": "LEGACY_SHARES",
      "service": "mocktimer-legacy-shares"
    }
  ],
  "routes": [
    {
      "pattern": "mocktimer.kr",
      "custom_domain": true
    }
  ],
  "assets": {
    "directory": "./dist",
    "binding": "ASSETS",
    "html_handling": "none",
    "not_found_handling": "404-page",
    "run_worker_first": true
  },
  "observability": {
    "enabled": false,
    "logs": {
      "enabled": false,
      "invocation_logs": false
    }
  },
  "vars": {
    "GREETING": "똑딱 타이머",
    "2": "two",
    "LEGACY_ROUTING": "on",
    "1": "one",
    "CLERK_JWT_KEY": "-----BEGIN PUBLIC KEY-----\nMIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8A\n-----END PUBLIC KEY-----\n",
    "SOURCE_REVISION": "0123456789abcdef0123456789abcdef01234567"
  },
  "d1_databases": [
    {
      "binding": "DB",
      "database_name": "mocktimer-members-production",
      "database_id": "11111111-1111-4111-8111-111111111111",
      "migrations_dir": "/Users/k/Developer/_management/workspaces/mock-exam-timer/vector-checkout/workers/migrations-members"
    },
    {
      "binding": "NOTICES_DB",
      "database_name": "mocktimer-notices-production",
      "database_id": "22222222-2222-4222-8222-222222222222",
      "migrations_dir": "/Users/k/Developer/_management/workspaces/mock-exam-timer/vector-checkout/workers/migrations-notices"
    }
  ]
}
`

func TestMockTimerDeployConfigSHA256MatchesMockTimerVector(t *testing.T) {
	digest, err := mockTimerDeployConfigSHA256([]byte(mockTimerConfigVectorRaw), mockTimerConfigVectorRoot)
	if err != nil {
		t.Fatal(err)
	}
	if digest != "d8ac1e6c806478665f98653d4cbc99b7e4cc148c5c59bb0df36f30c59ab34113" {
		t.Fatalf("deploy config digest diverged from MockTimer JS: %s", digest)
	}
}

func TestMockTimerDeployConfigSHA256RejectsUnsafeConfig(t *testing.T) {
	cases := map[string]struct {
		raw  string
		root string
	}{
		"empty":                    {raw: "", root: mockTimerConfigVectorRoot},
		"relative root":            {raw: mockTimerConfigVectorRaw, root: "relative/root"},
		"unclean root":             {raw: mockTimerConfigVectorRaw, root: mockTimerConfigVectorRoot + "/../vector-checkout"},
		"trailing garbage":         {raw: mockTimerConfigVectorRaw + " {}", root: mockTimerConfigVectorRoot},
		"duplicate key":            {raw: `{"main":"/root/a.ts","main":"/root/b.ts"}`, root: "/root"},
		"number value":             {raw: `{"main":"/root/a.ts","workers_dev":0}`, root: "/root"},
		"main outside root":        {raw: `{"main":"/outside/workers/index.ts"}`, root: "/root"},
		"main relative dot":        {raw: `{"main":"./workers/index.ts"}`, root: "/root"},
		"main empty":               {raw: `{"main":""}`, root: "/root"},
		"main null":                {raw: `{"main":null}`, root: "/root"},
		"assets dir outside root":  {raw: `{"assets":{"directory":"/outside/dist"}}`, root: "/root"},
		"d1 migrations outside":    {raw: `{"d1_databases":[{"migrations_dir":"/outside/migrations"}]}`, root: "/root"},
		"d1 migrations null":       {raw: `{"d1_databases":[{"migrations_dir":null}]}`, root: "/root"},
		"d1 migrations non-string": {raw: `{"d1_databases":[{"migrations_dir":false}]}`, root: "/root"},
		"invalid json":             {raw: `{"main":}`, root: "/root"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			if digest, err := mockTimerDeployConfigSHA256([]byte(test.raw), test.root); err == nil || digest != "" {
				t.Fatalf("unsafe config accepted: digest=%q err=%v", digest, err)
			}
		})
	}
}

func TestMockTimerProductionConfigIdentity(t *testing.T) {
	raw := `{"name":"mocktimer-members-production","account_id":"a3f7ae5cc3a22033fa53964e935c413a","main":"/root/workers/index.ts","vars":{"ENVIRONMENT":"production"}}`
	_, tree, err := mockTimerDeployConfigDigest([]byte(raw), "/root")
	if err != nil {
		t.Fatal(err)
	}
	identity, err := mockTimerProductionConfigIdentity(tree)
	if err != nil || identity.WorkerName != mockTimerVersionWorker ||
		identity.AccountID != mockTimerVersionAccount || identity.Environment != "production" {
		t.Fatalf("identity mismatch: %+v %v", identity, err)
	}
	for name, bad := range map[string]string{
		"missing name":        `{"account_id":"a3f7ae5cc3a22033fa53964e935c413a","main":"/root/workers/index.ts","vars":{"ENVIRONMENT":"production"}}`,
		"missing account":     `{"name":"mocktimer-members-production","main":"/root/workers/index.ts","vars":{"ENVIRONMENT":"production"}}`,
		"missing vars":        `{"name":"mocktimer-members-production","account_id":"a3f7ae5cc3a22033fa53964e935c413a","main":"/root/workers/index.ts"}`,
		"missing environment": `{"name":"mocktimer-members-production","account_id":"a3f7ae5cc3a22033fa53964e935c413a","main":"/root/workers/index.ts","vars":{}}`,
		"non-string name":     `{"name":false,"account_id":"a3f7ae5cc3a22033fa53964e935c413a","main":"/root/workers/index.ts","vars":{"ENVIRONMENT":"production"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, badTree, err := mockTimerDeployConfigDigest([]byte(bad), "/root")
			if err == nil {
				if identity, err := mockTimerProductionConfigIdentity(badTree); err == nil {
					t.Fatalf("invalid config identity accepted: %+v", identity)
				}
			}
		})
	}
}
