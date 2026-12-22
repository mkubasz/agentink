package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

// G11 (Must not 4): every class of secret the timeline can carry is masked.
func TestRedactEachSecretClass(t *testing.T) {
	t.Parallel()

	r := New("tvly-dev-EQUIPMENT-VALUE-123", "x1", `pa"ss\word-9876`)

	cases := map[string]struct{ in, secret string }{
		"hub env value":           {`curl -H "k: tvly-dev-EQUIPMENT-VALUE-123" x`, "EQUIPMENT-VALUE-123"},
		"hub env value as JSON":   {`{"command":"login pa\"ss\\word-9876"}`, `word-9876`},
		"device token line":       {"user:   kindle\ntoken:  ABCDEFGHIJKLMNOPQRSTUVWX\nThe token", "ABCDEFGHIJKLMNOPQRSTUVWX"},
		"authorization header":    {`curl -H 'Authorization: Bearer abc.def-ghi' u`, "abc.def-ghi"},
		"authorization json":      {`{"authorization":"Basic dXNlcjpwYXNz"}`, "dXNlcjpwYXNz"},
		"KEY= assignment":         {"export ANTHROPIC_API_KEY=plainvalue42 && run", "plainvalue42"},
		"TOKEN= assignment":       {"GITLAB_TOKEN='quoted-tok-77'", "quoted-tok-77"},
		"SECRET in JSON":          {`{"client_secret": "s3cr3t-json"}`, "s3cr3t-json"},
		"password=":               {"psql password=hunter2hunter2", "hunter2hunter2"},
		"anthropic key":           {"use sk-ant-api03-AbCdEfGhIjKlMnOpQrStUv here", "AbCdEfGhIjKlMnOpQrStUv"},
		"openai key":              {"sk-proj-AbCdEfGhIjKlMnOpQrStUvWx", "AbCdEfGhIjKlMnOpQrStUvWx"},
		"github token":            {"ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"},
		"gitlab token":            {"glpat-AbCdEfGhIjKlMnOpQrSt", "AbCdEfGhIjKlMnOpQrSt"},
		"slack token":             {"xoxb-1234-5678-AbCdEfGh", "1234-5678-AbCdEfGh"},
		"aws key id":              {"AKIAABCDEFGHIJKLMNOP", "AKIAABCDEFGHIJKLMNOP"},
		"google key":              {"AIzaSyAbCdEfGhIjKlMnOpQrStUvWxYz012345678", "SyAbCdEfGhIjKlMnOpQrStUvWxYz012345678"},
		"tavily key":              {"tvly-AbCdEfGhIjKlMnOp", "AbCdEfGhIjKlMnOp"},
		"jwt":                     {"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U", "dozjgNryP4J3jVmNHl0w5N"},
		"escaped quoted .env":     {`{"stdout":"DB_PASSWORD=\"hunter2hunter2\"\n"}`, "hunter2hunter2"},
		"escaped quoted yaml":     {`{"stdout":"password: \"s3cretvalue\""}`, "s3cretvalue"},
		"escaped JSON name":       {`{"content":"{\"client_secret\": \"s3cr3t-nested\"}"}`, "s3cr3t-nested"},
		"escaped authorization":   {`{"stdout":"{\"Authorization\":\"Bearer abc.nested-77\"}"}`, "abc.nested-77"},
		"backslash in value json": {`{"stdout":"DB_PASSWORD=ab\\cd1234XYZ\n"}`, "cd1234XYZ"},
		"backslash in value raw":  {"DB_PASSWORD=ab\\cd1234XYZ", "cd1234XYZ"},
		"backslash in bearer":     {`{"stdout":"Authorization: Bearer abc\\def999"}`, "def999"},
		"private key block":       {"-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAA\n-----END OPENSSH PRIVATE KEY-----", "b3BlbnNzaC1rZXktdjEAAAA"},
	}

	for name, c := range cases {
		got := r.String(c.in)
		if strings.Contains(got, c.secret) || !strings.Contains(got, Mask) {
			t.Errorf("%s: %q", name, got)
		}
	}

	// A short env value ("x1") would mask ordinary text; it is not a secret
	// worth that, and plain text stays as it was.
	if got := r.String("run x1 then ls -la"); got != "run x1 then ls -la" {
		t.Fatalf("plain text changed: %q", got)
	}
}

// A masked value ends where its line, field or quote ends, at every depth of
// JSON escaping a tool's output can carry (the output as JSON, a file's JSON
// inside it): what follows stays readable, and the secret goes whole. A second
// pass (agentink-service's, over the adapter's) changes nothing.
func TestRedactKeepsWhatFollowsAndMasksEveryDepth(t *testing.T) {
	t.Parallel()

	r := New()

	cases := map[string]struct{ in, secret, keep string }{
		"env lines in json":        {`{"stdout":"DB_PASSWORD=hunter2hunter2\nDB_HOST=localhost\n"}`, "hunter2hunter2", `\nDB_HOST=localhost\n`},
		"command after export":     {`{"command":"export API_KEY=abc12345xyz\nnpm run build"}`, "abc12345xyz", `\nnpm run build`},
		"yaml raw lines":           {"password: s3cretvalue\n  host: db.local", "s3cretvalue", "\n  host: db.local"},
		"header after bearer":      {`{"stdout":"Authorization: Bearer tok-abc-999\nContent-Type: application/json"}`, "tok-abc-999", `\nContent-Type: application/json`},
		"quoted value at depth 2":  {`{"content":"{\"deploy\": \"API_TOKEN=\\\"tok-abc12345\\\" node x\"}"}`, "tok-abc12345", `node x`},
		"json name at depth 2":     {`{"content":"{\\\"api_key\\\":\\\"abc12345zz\\\",\\\"n\\\":1}"}`, "abc12345zz", `n\\\":1`},
		"authorization at depth 2": {`{"content":"{\\\"Authorization\\\":\\\"Bearer tok-abc-999\\\"}"}`, "tok-abc-999", `}`},
		"backslash pair in value":  {`{"stdout":"DB_PASSWORD=ab\\ncd1234XYZ\nNEXT=1"}`, "cd1234XYZ", `\nNEXT=1`},
	}

	for name, c := range cases {
		got := r.String(c.in)
		if strings.Contains(got, c.secret) || !strings.Contains(got, Mask) || !strings.Contains(got, c.keep) {
			t.Errorf("%s: %q", name, got)
		}

		if again := r.String(got); again != got {
			t.Errorf("%s: a second pass changed %q to %q", name, got, again)
		}
	}
}

// nOne is the field after a secret that has to survive its masking.
const nOne = `"n": 1`

// DQ2 A: JSON is decoded and each text masked as plain text, so a backslash
// in a raw secret, a quoted value with spaces and a line break at any depth
// mask the whole secret and nothing after it.
func TestRedactMasksDecodedText(t *testing.T) {
	t.Parallel()

	r := New()

	cases := map[string]struct{ in, secret, keep string }{
		"raw tab escape in value":          {`DB_PASSWORD=Xy7\tq9Lm2Pz`, `q9Lm2Pz`, `DB_PASSWORD=`},
		"raw newline escape in value":      {`password=Ab3\nZ9qLm2Q done`, `Z9qLm2Q`, ` done`},
		"quoted value with spaces":         {`DB_PASSWORD="correct horse battery staple" next`, "horse", `" next`},
		"single quoted yaml":               {"password: 'two words here'\nhost: db", "words", "\nhost: db"},
		"quoted spaces in json":            {`{"stdout":"DB_PASSWORD=\"correct horse\"\nDB_HOST=localhost\n"}`, "horse", `\nDB_HOST=localhost\n`},
		"escaped name, spaced value":       {`{\"client_secret\": \"my long secret\", \"n\": 1}`, "long", `\"n\": 1`},
		"line break at depth 2":            {`{"content":"{\"env\":\"DB_PASSWORD=hunter3hunter3\\nDB_HOST=localhost\\nDB_USER=admin\"}"}`, "hunter3hunter3", `DB_HOST=localhost\\nDB_USER=admin`},
		"number under a secret name":       {`{"api_key": 1234567890, "n": 2}`, "1234567890", `"n": 2`},
		"object under a secret name":       {`{"credentials": {"id": "u1", "value": "v-secret-9"}, "n": 2}`, "v-secret-9", `"n": 2`},
		"scheme kept in json":              {`{"Authorization":"Bearer tok-abc-999","n":1}`, "tok-abc-999", `"Bearer [redacted]","n":1`},
		"escaped quote inside value":       {`password="ab\"cd efgh" x`, "efgh", `" x`},
		"token line quoted":                {`token: "Bearer s3cr3t-opaque-tok" next`, "s3cr3t-opaque-tok", `" next`},
		"spaced json key":                  {`{"Secret Key": "zzSECRETzz99", "n": 1}`, "zzSECRETzz99", nOne},
		"colon json key":                   {`{"aws:secretAccessKey": "awsSECRET99", "n": 1}`, "awsSECRET99", nOne},
		"nested object after a key":        {`{"data": {"password": "abc def"}, "n": 1}`, "abc def", nOne},
		"array under a secret name":        {`{"password": ["a b", "c"], "n": 1}`, "a b", nOne},
		"array element is not a key":       {`[{"token": "a1b2c3d4"}, "token", "visible"]`, "a1b2c3d4", `"token", "visible"`},
		"python dict repr":                 {`{'DB_PASSWORD': 'hunter4hunter4', 'debug': True}`, "hunter4hunter4", `'debug': True`},
		"python dict repr, authorization":  {`{'User-Agent': 'requests', 'Authorization': 'Bearer 9f8e7d6c5b4a3928 x'}`, "9f8e7d6c5b4a3928", `'Bearer [redacted]'}`},
		"proxy authorization keeps scheme": {`{"Proxy-Authorization":"Basic abc def","n":1}`, "abc def", `"Basic [redacted]","n":1`},
		"python bytes value":               {`b'DB_PASSWORD': b'hunter5hunter5', b'X': 1`, "hunter5hunter5", `b'X': 1`},
		"python raw string value":          {`app.secret_key = r'_5#y2L"F4Q8z zz9' # dev`, "F4Q8z", `' # dev`},
		"authorization bytes value":        {`{'Authorization': b'Bearer 9f8e7d6c5b4a3928 x'}`, "9f8e7d6c5b4a3928", `'}`},
		"escaped quote, unquoted value":    {`export PASSWORD=abc\"def123 next`, "def123", ` next`},
		"unterminated quote stops at eol":  {"password=\"abc def\nnext line", "abc def", "\nnext line"},
		"shape after an escaped newline":   {`x\nsk-ant-api03-AbCdEfGhIjKlMnOpQrStUv`, "AbCdEfGhIjKlMnOpQrStUv", `x\n`},
		"aws id after an escaped tab":      {`x\tAKIAABCDEFGHIJKLMNOP y`, "AKIAABCDEFGHIJKLMNOP", `x\t`},
		"jwt after an escaped newline":     {`x\neyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N`, "dozjgNryP4J3", `x\n`},
	}

	for name, c := range cases {
		got := r.String(c.in)
		if strings.Contains(got, c.secret) || !strings.Contains(got, Mask) || !strings.Contains(got, c.keep) {
			t.Errorf("%s: %q", name, got)
		}

		if again := r.String(got); again != got {
			t.Errorf("%s: a second pass changed %q to %q", name, got, again)
		}
	}

	for _, plain := range []string{"keyboard monkey", "tokens: 5", `{"max_tokens":4096,"input_tokens":123}`, `{"a":"b"}`} {
		if got := r.String(plain); got != plain {
			t.Errorf("plain text changed: %q → %q", plain, got)
		}
	}
}

// A string masking leaves unchanged keeps its bytes, and a secret three
// documents deep (a field's JSON, a file's JSON, a JSON value inside it) is
// still decoded, not guessed.
func TestRedactKeepsBytesAndDecodesThreeDeep(t *testing.T) {
	t.Parallel()

	in := `{"a":"x\/y é","password":"pw-123456"}`
	if got := Patterns(in); got != `{"a":"x\/y é","password":"[redacted]"}` {
		t.Fatalf("bytes changed: %q", got)
	}

	inner := `{"credentials": {"id": "x y z"}, "n": 1}`

	doc := inner
	for range 2 {
		b, err := json.Marshal(map[string]string{"f": doc})
		if err != nil {
			t.Fatal(err)
		}

		doc = string(b)
	}

	if got := Patterns(doc); strings.Contains(got, "y z") || !strings.Contains(got, Mask) {
		t.Fatalf("three deep: %q", got)
	}
}

// D17 A: a push is held on the shape of a key; the header of a private key is
// enough, and the boundary before a key is not part of it.
func TestKeyShapes_FindKeysByRule(t *testing.T) {
	t.Parallel()

	const awsID = "AKIAABCDEFGHIJKLMNOP"

	found := map[string]string{}

	for _, k := range KeyShapes() {
		for _, m := range k.Find("id = \"" + awsID + "\"\n-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA") {
			found[k.Rule] = m.Text
		}
	}

	if found["aws-access-key"] != awsID {
		t.Errorf("aws key: %q", found["aws-access-key"])
	}

	if found["private-key"] != "-----BEGIN OPENSSH PRIVATE KEY-----" {
		t.Errorf("a header alone is a key: %q", found["private-key"])
	}

	if len(found) != 2 {
		t.Errorf("found %v", found)
	}
}
