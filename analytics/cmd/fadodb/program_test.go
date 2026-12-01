package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MojoHand70/fadodb/postgres"
)

// The program with the analytical engine, built and run as an operator
// runs it (ADR-0089): a database it serves keeps a copy of its
// documents beside its own file, and the flow of a class is answered
// from the copy. The test builds the program once; or it is given one,
// in FADODB_PROGRAM, and tries that: the very file a release publishes
// (scripts/program.sh try).

var served = regexp.MustCompile(`serving \S+ at (http://\S+)`)

func built(t *testing.T) string {
	t.Helper()
	if given := os.Getenv("FADODB_PROGRAM"); given != "" {
		if _, err := os.Stat(given); err != nil {
			t.Fatalf("the program to try, FADODB_PROGRAM: %v", err)
		}
		return given
	}
	bin := filepath.Join(t.TempDir(), "fadodb")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("the program does not build: %v\n%s", err, out)
	}
	return bin
}

// tool runs the program to its end and answers what it printed.
func tool(t *testing.T, bin string, args ...string) string {
	t.Helper()
	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("fadodb %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func TestTheProgramWithTheEngine(t *testing.T) {
	bin := built(t)
	if got := tool(t, bin, "version"); !strings.Contains(got, "with the analytical engine") {
		t.Errorf("the program says of itself: %s", got)
	}
	dir := t.TempDir()
	db := filepath.Join(dir, "acme.fado")
	settings := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settings, []byte(`{"analytics": {"memory": "512MB", "threads": 2}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	said := runs(t, bin, db, "--settings", settings)
	if !strings.Contains(said, "beside the database") {
		t.Errorf("the server did not say where its copy is:\n%s", said)
	}
	// The copy stands beside the database.
	if st, err := os.Stat(db + ".duckdb"); err != nil || st.Size() == 0 {
		t.Errorf("the copy beside the database: %v", err)
	}
}

// The same program on a database on Postgres (ADR-0104): it is made,
// served and checked by its address, its copy is kept in the folder
// the settings name, the read-only SQL command reads as the second
// user, and the password of neither address is printed anywhere.
func TestTheProgramOnPostgres(t *testing.T) {
	address := os.Getenv("FADODB_POSTGRES")
	switch address {
	case "":
		t.Skip("FADODB_POSTGRES names no Postgres server")
	case "must":
		t.Fatal("FADODB_POSTGRES=must, and no address of a Postgres server was given")
	}
	bin := built(t)
	admin, err := postgres.Open(address, "")
	if err != nil {
		t.Fatal(err)
	}
	var mark [5]byte
	if _, err := rand.Read(mark[:]); err != nil {
		t.Fatal(err)
	}
	schema, reader := "fado_p_"+hex.EncodeToString(mark[:]), "fado_pr_"+hex.EncodeToString(mark[:])
	sandboxSchema := "fado_s_" + hex.EncodeToString(mark[:])
	if _, err := admin.Exec(`CREATE ROLE "` + reader + `" LOGIN PASSWORD 'r3ader-s3cret'`); err != nil {
		t.Fatalf("make the reader: %v", err)
	}
	t.Cleanup(func() {
		for _, stmt := range []string{`DROP SCHEMA IF EXISTS "` + schema + `" CASCADE`, `DROP SCHEMA IF EXISTS "` + sandboxSchema + `" CASCADE`, `DROP OWNED BY "` + reader + `"`, `DROP ROLE "` + reader + `"`} {
			if _, err := admin.Exec(stmt); err != nil {
				t.Errorf("%s: %v", stmt, err)
			}
		}
		admin.Close()
	})
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := u.User.Password()
	q := u.Query()
	q.Set("schema", schema)
	u.RawQuery = q.Encode()
	db := u.String()
	u.User = url.UserPassword(reader, "r3ader-s3cret")
	q.Del("schema")
	u.RawQuery = q.Encode()
	readerAddress := u.String()

	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	folder, _ := json.Marshal(dir)
	if err := os.WriteFile(settings, []byte(`{"analytics": {"memory": "512MB", "threads": 2, "folder": `+string(folder)+`}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Before it is made, there is no database there, and asking makes
	// none.
	out, err := exec.Command(bin, "check", db).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "there is no database at") {
		t.Errorf("the check of a database that is not made: %v\n%s", err, out)
	}
	said := string(out) + runs(t, bin, db, "--settings", settings, "--sql-reader", readerAddress)
	if !strings.Contains(said, "in the folder "+dir) {
		t.Errorf("the server did not say where its copy is:\n%s", said)
	}
	copies, _ := filepath.Glob(filepath.Join(dir, "*.duckdb"))
	if len(copies) != 1 {
		t.Errorf("the copy in the folder: %v", copies)
	}
	said += tool(t, bin, "check", db)
	if !strings.Contains(said, "every seal matches") {
		t.Errorf("the check of the database:\n%s", said)
	}
	out, err = exec.Command(bin, "init", db).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "exists") {
		t.Errorf("a database made where one is: %v\n%s", err, out)
	}
	said += string(out)
	// A sandbox of it, in a schema of its own, named after the schema
	// (ADR-0110); made once.
	su, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	sq := su.Query()
	sq.Set("schema", sandboxSchema)
	su.RawQuery = sq.Encode()
	sandbox := su.String()
	var key, sandboxSaid bytes.Buffer
	made := exec.Command(bin, "sandbox", "new", sandbox, "--of", db, "--admin", "ann")
	made.Stdout, made.Stderr = &key, &sandboxSaid
	if err := made.Run(); err != nil || !strings.HasPrefix(key.String(), "fado_") ||
		!strings.Contains(sandboxSaid.String(), "made the sandbox") || !strings.Contains(sandboxSaid.String(), " of "+schema+", without its documents") ||
		!strings.Contains(sandboxSaid.String(), "not in the sandbox: the class Invoice, which belongs to no app") {
		t.Errorf("a sandbox on Postgres: %v\n%s", err, sandboxSaid.String())
	}
	said += sandboxSaid.String() + tool(t, bin, "check", sandbox)
	out, err = exec.Command(bin, "sandbox", "new", sandbox, "--of", db, "--admin", "ann").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "exists; a sandbox is made where there is none") {
		t.Errorf("a sandbox made again on Postgres: %v\n%s", err, out)
	}
	said += string(out)
	// A password stands in an address between a colon and an @.
	for _, secret := range []string{":" + password + "@", "r3ader-s3cret"} {
		if strings.Contains(said, secret) {
			t.Errorf("the program printed a password:\n%s", said)
		}
	}
}

// runs makes the database, serves it with the flags given, asks it
// what an operator would, and stops the server. It answers everything
// the program printed on the way.
func runs(t *testing.T, bin, db string, flags ...string) string {
	t.Helper()
	said := tool(t, bin, "init", db)
	said += tool(t, bin, "user", "add", "olga", "--kind", "person", "--system", "administrators", "--system", "designers", "--system", "analysts", "--db", db)
	key := ""
	for _, word := range strings.Fields(tool(t, bin, "key", "new", "olga", "--label", "test", "--db", db)) {
		if strings.HasPrefix(word, "fado_") {
			key = word
		}
	}
	if key == "" {
		t.Fatal("the program printed no key")
	}

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	server := exec.CommandContext(ctx, bin, append([]string{"serve", db, "--listen", "127.0.0.1:0"}, flags...)...)
	server.Cancel = func() error {
		// Windows has no interrupt to send to another process: the
		// server is ended there, and the database is the file it left.
		if runtime.GOOS == "windows" {
			return server.Process.Kill()
		}
		return server.Process.Signal(os.Interrupt)
	}
	server.WaitDelay = 10 * time.Second
	errs, err := server.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	// What the server says when it starts: where it serves, and that it
	// keeps the copy.
	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(errs)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	base, keeps := "", false
	deadline := time.After(30 * time.Second)
	for base == "" || !keeps {
		select {
		case line, open := <-lines:
			if !open {
				t.Fatalf("the server ended before it served; it keeps the copy: %v\n%s", keeps, said)
			}
			said += line + "\n"
			if m := served.FindStringSubmatch(line); m != nil {
				base = m[1]
			}
			keeps = keeps || strings.Contains(line, "it keeps a copy of the documents")
		case <-deadline:
			t.Fatalf("the server did not say where it serves and that it keeps a copy: %q, %v\n%s", base, keeps, said)
		}
	}
	rest := make(chan string, 1)
	go func() {
		var b strings.Builder
		for line := range lines {
			b.WriteString(line + "\n")
		}
		rest <- b.String()
	}()

	ask := func(command, body string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest("POST", base+"/v1/"+command, bytes.NewReader([]byte(body)))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s: %s\n%s", command, res.Status, raw)
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s answered what is no JSON: %s", command, raw)
		}
		return out
	}
	ask("define_class", `{"definition": {"name": "Invoice", "title": "number",
 "variables": {"number": {"type": "text", "required": true}},
 "states": {"initial": "draft", "list": ["draft", "review"]},
 "transitions": [{"name": "file", "from": "draft", "to": "review"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "TRUE"}}}`)
	for i := 1; i <= 5; i++ {
		ask("create", fmt.Sprintf(`{"class": "Invoice", "id": "i-%d", "values": {"number": "FV-%d"}}`, i, i))
	}
	ask("transition", `{"class": "Invoice", "id": "i-1", "transition": "file"}`)
	ask("transition", `{"class": "Invoice", "id": "i-2", "transition": "file"}`)
	flow, _ := ask("flow", `{"class": "Invoice"}`)["flow"].(map[string]any)
	in := map[string]float64{}
	states, _ := flow["states"].([]any)
	for _, st := range states {
		m, _ := st.(map[string]any)
		name, _ := m["name"].(string)
		in[name], _ = m["documents"].(float64)
	}
	if in["draft"] != 3 || in["review"] != 2 {
		t.Errorf("the flow the server answered: %v", flow)
	}
	// An analyst's question in SQL, over the view of the class, with
	// its name in quotes, as both databases take it.
	rows, _ := ask("sql", `{"statement": "SELECT count(*) FROM \"Invoice\" WHERE state = ?", "args": ["review"]}`)["rows"].([]any)
	if first, _ := rows[0].([]any); len(rows) != 1 || len(first) != 1 || first[0] != 2.0 {
		t.Errorf("the SQL command answered: %v", rows)
	}
	stop()
	if err := server.Wait(); err != nil && ctx.Err() == nil {
		t.Errorf("the server ended with %v", err)
	}
	return said + <-rest
}
