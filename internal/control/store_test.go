package control

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMigrationLockAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "conduit.db")
	legacy, e := sql.Open("sqlite", path)
	if e != nil {
		t.Fatal(e)
	}
	_, e = legacy.Exec(`CREATE TABLE connection_logs(id TEXT PRIMARY KEY,host TEXT,port INTEGER,user TEXT,connected_at INTEGER,disconnected_at INTEGER,error TEXT,recording_path TEXT); INSERT INTO connection_logs VALUES('legacy','host',22,'ubuntu',1700000000000,1700000001000,'','')`)
	if e != nil {
		t.Fatal(e)
	}
	legacy.Close()
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	l, e := s.Log("legacy", "")
	if e != nil || l.Owner != "" || l.Started != 1700000000 || *l.Ended != 1700000001 {
		t.Fatalf("legacy migration %+v %v", l, e)
	}
	if _, e = s.Log("legacy", "alice"); e != sql.ErrNoRows {
		t.Fatal("legacy log assigned to user")
	}
	if e = s.Bootstrap(" ADMIN ", "temporary-password"); e != nil {
		t.Fatal(e)
	}
	users, _ := s.Users()
	token, _, e := s.NewLogin(users[0])
	if e != nil {
		t.Fatal(e)
	}
	if other, e := Open(path); e == nil {
		other.Close()
		t.Fatal("second process acquired database")
	}
	if _, _, e = s.Login(TokenHash(token)); e != nil {
		t.Fatal("failed second open invalidated login")
	}
	if e = s.AddLog(Log{ID: "running", Owner: users[0].ID, Host: "test", Port: 22, Username: "ubuntu", Started: time.Now().Unix()}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("DELETE FROM ssh_session_records WHERE id='legacy'"); e != nil {
		t.Fatal(e)
	}
	s.Close()
	s, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if _, _, e = s.Login(TokenHash(token)); e != sql.ErrNoRows {
		t.Fatal("old login survived restart")
	}
	if _, e = s.Log("legacy", ""); e != sql.ErrNoRows {
		t.Fatal("deleted legacy log reimported")
	}
	l, e = s.Log("running", "")
	if e != nil || l.Ended == nil || l.Reason != "server_restart" {
		t.Fatal(l, e)
	}
	if e = s.Bootstrap("other", "temporary-password"); e == nil {
		t.Fatal("bootstrap repeated")
	}
	stat, e := os.Stat(path)
	if e != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("unsafe DB permissions", e)
	}
}
func TestMutationRollsBackWithoutAudit(t *testing.T) {
	s, e := Open(":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if e = s.Save("admin", "target", "existing", "", map[string]string{"name": "original"}); e != nil {
		t.Fatal(e)
	}
	before, _ := s.Audit(0)
	e = s.Mutation("admin", "target.save", "existing", "", func(tx *sql.Tx) error {
		if e := Put(tx, "target", "existing", "", map[string]string{"name": "replacement"}); e != nil {
			return e
		}
		return errors.New("reject")
	})
	if e == nil {
		t.Fatal("mutation not rejected")
	}
	var target map[string]string
	if e = s.Get("target", "existing", &target); e != nil || target["name"] != "original" {
		t.Fatal("partial mutation", target, e)
	}
	after, _ := s.Audit(0)
	if len(after) != len(before) {
		t.Fatal("failed mutation added success audit")
	}
}
func TestPasswordHashesAndAuthVersion(t *testing.T) {
	h1, e := HashPassword("safe-password-123")
	if e != nil {
		t.Fatal(e)
	}
	h2, _ := HashPassword("safe-password-123")
	if h1 == h2 || strings.Contains(h1, "safe-password") || !Verify("safe-password-123", h1) || Verify("wrong", h1) {
		t.Fatal("password hash incorrect")
	}
	s, e := Open(":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if e = s.SaveUser("offline", User{ID: "admin", Login: " ADMIN ", Name: "Admin", Role: "admin", Enabled: true, Hash: h1}); e != nil {
		t.Fatal(e)
	}
	u, _ := s.User("admin")
	token, _, _ := s.NewLogin(u)
	u.Name = "New Name"
	if e = s.SaveUser("admin", u); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.Login(TokenHash(token)); e != nil {
		t.Fatal("name change invalidated login")
	}
	u, _ = s.User("admin")
	u.Role = "user"
	if e = s.SaveUser("admin", u); e == nil {
		t.Fatal("last admin demoted")
	}
}

func TestV2ToV3MigrationAndCLILoginAndLogSource(t *testing.T) {
	// Create a simulated v2 database without login_sessions.kind or ssh_session_records.source.
	path := filepath.Join(t.TempDir(), "v2.db")
	raw, e := sql.Open("sqlite", path)
	if e != nil {
		t.Fatal(e)
	}
	v2Schema := `
CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY);
CREATE TABLE web_users(id TEXT PRIMARY KEY,login TEXT UNIQUE NOT NULL,name TEXT NOT NULL,role TEXT NOT NULL,enabled INTEGER NOT NULL,must_change INTEGER NOT NULL,version INTEGER NOT NULL,hash TEXT NOT NULL);
CREATE TABLE login_sessions(hash TEXT PRIMARY KEY,user_id TEXT NOT NULL,version INTEGER NOT NULL,csrf TEXT NOT NULL,created INTEGER NOT NULL,active INTEGER NOT NULL);
CREATE TABLE control_objects(kind TEXT NOT NULL,id TEXT NOT NULL,parent TEXT NOT NULL,body TEXT NOT NULL,PRIMARY KEY(kind,id));
CREATE TABLE ssh_session_records(id TEXT PRIMARY KEY,owner TEXT,account TEXT,session TEXT,host TEXT NOT NULL,port INTEGER NOT NULL,username TEXT NOT NULL,started INTEGER NOT NULL,ended INTEGER,error TEXT NOT NULL,reason TEXT NOT NULL,path TEXT NOT NULL);
CREATE TABLE audit_events(id INTEGER PRIMARY KEY AUTOINCREMENT,actor TEXT NOT NULL,action TEXT NOT NULL,resource TEXT NOT NULL,reason TEXT NOT NULL,at INTEGER NOT NULL);
INSERT INTO schema_migrations VALUES(1),(2);
INSERT INTO ssh_session_records VALUES('old-web','alice','acct1','sess1','10.0.0.1',22,'ubuntu',1700000000,1700000010,'','client_closed','');
`
	if _, e = raw.Exec(v2Schema); e != nil {
		t.Fatal(e)
	}
	raw.Close()

	s, e := Open(path)
	if e != nil {
		t.Fatalf("Open v2 db: %v", e)
	}
	var v3Count int
	if e = s.DB.QueryRow("SELECT count(*) FROM schema_migrations WHERE version=3").Scan(&v3Count); e != nil || v3Count != 1 {
		t.Fatalf("expected version=3 migration recorded, got count=%d err=%v", v3Count, e)
	}

	// Old log should default to source='web'.
	oldLog, e := s.Log("old-web", "")
	if e != nil || oldLog.Source != "web" {
		t.Fatalf("expected migrated old log source=web, got %+v err=%v", oldLog, e)
	}

	// Add CLI log and verify Source='cli'.
	now := time.Now().Unix()
	if e = s.AddLog(Log{
		ID:        "cli-log-1",
		Owner:     "alice",
		AccountID: "acct1",
		Host:      "10.0.0.1",
		Port:      22,
		Username:  "ubuntu",
		Started:   now,
		Ended:     &now,
		Reason:    "cli_cert_issued",
		Source:    "cli",
	}); e != nil {
		t.Fatal(e)
	}
	cliLog, e := s.Log("cli-log-1", "alice")
	if e != nil || cliLog.Source != "cli" || cliLog.Reason != "cli_cert_issued" {
		t.Fatalf("unexpected cli log: %+v err=%v", cliLog, e)
	}
	logs, e := s.Logs("alice", "")
	if e != nil || len(logs) != 2 {
		t.Fatalf("expected 2 logs for alice, got %d err=%v", len(logs), e)
	}

	// Create user, issue both web and CLI logins.
	hash, _ := HashPassword("safe-password-123")
	if e = s.SaveUser("offline", User{ID: "alice", Login: "alice", Name: "Alice", Role: "user", Enabled: true, Hash: hash}); e != nil {
		t.Fatal(e)
	}
	u, _ := s.User("alice")
	webTok, _, e := s.NewLogin(u)
	if e != nil {
		t.Fatal(e)
	}
	cliTok, e := s.NewCLILogin(u)
	if e != nil {
		t.Fatal(e)
	}

	// Web Login rejects CLI token; CLI Login rejects Web token.
	if _, _, e = s.Login(TokenHash(cliTok)); !errors.Is(e, ErrLoginExpired) {
		t.Fatalf("expected ErrLoginExpired for CLI token in Web Login, got %v", e)
	}
	if _, _, e = s.CLILogin(TokenHash(webTok)); !errors.Is(e, ErrLoginExpired) {
		t.Fatalf("expected ErrLoginExpired for Web token in CLILogin, got %v", e)
	}

	// CLI login remains valid after 60+ minutes (idle timeout does not apply), and expires at 24h.
	if _, e = s.DB.Exec("UPDATE login_sessions SET created=?, active=? WHERE hash=?", now-2*3600, now-2*3600, TokenHash(cliTok)); e != nil {
		t.Fatal(e)
	}
	if _, gotUser, e := s.CLILogin(TokenHash(cliTok)); e != nil || gotUser.ID != "alice" {
		t.Fatalf("expected CLI login valid after 2h, got user=%+v err=%v", gotUser, e)
	}

	// Restarting Store clears web logins but keeps unexpired CLI logins.
	s.Close()
	s, e = Open(path)
	if e != nil {
		t.Fatalf("reopen v3 db: %v", e)
	}
	defer s.Close()
	if _, _, e = s.Login(TokenHash(webTok)); e != sql.ErrNoRows {
		t.Fatalf("expected web login cleared on restart, got %v", e)
	}
	if _, _, e = s.CLILogin(TokenHash(cliTok)); e != nil {
		t.Fatalf("expected unexpired CLI login preserved on restart, got %v", e)
	}

	// Expired CLI login (>= 24h) fails CLILogin.
	if _, e = s.DB.Exec("UPDATE login_sessions SET created=? WHERE hash=?", now-24*3600, TokenHash(cliTok)); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.CLILogin(TokenHash(cliTok)); !errors.Is(e, ErrLoginExpired) {
		t.Fatalf("expected ErrLoginExpired after 24h, got %v", e)
	}

	// RevokeUser removes CLI logins as well.
	cliTok2, e := s.NewCLILogin(u)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.RevokeUser("alice"); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.CLILogin(TokenHash(cliTok2)); e != sql.ErrNoRows {
		t.Fatalf("expected RevokeUser to delete CLI login, got %v", e)
	}
}
