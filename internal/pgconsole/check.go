package pgconsole

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func checkInstalled(ctx context.Context, public bool) error {
	login, err := installedCredentials()
	if err != nil {
		return err
	}
	base := "http://127.0.0.1:9876"
	if public {
		base = "https://" + domain
	}
	if err := check(ctx, base, login); err != nil {
		return err
	}
	fmt.Println("pgconsole checks passed: login required, wrong password rejected, authenticated SQL, read-only database role and logout verified.")
	return nil
}

func installedCredentials() (credentials, error) {
	login, err := loadCredentials()
	if err != nil {
		return credentials{}, err
	}
	if err := protected(configDir+"/pgconsole.toml", 0640); err != nil {
		return credentials{}, err
	}
	config, err := os.ReadFile(configDir + "/pgconsole.toml")
	if err != nil || !bytes.Equal(config, renderConfig(login)) {
		return credentials{}, errors.New("installed configuration differs from the expected read-only configuration")
	}
	return login, nil
}

type checker struct {
	client *http.Client
	base   string
	cookie string
}

func (c *checker) request(ctx context.Context, path string, value any, stream bool) (int, []byte, http.Header, error) {
	var data []byte
	var err error
	if value != nil {
		data, err = json.Marshal(value)
		if err != nil {
			return 0, nil, nil, errors.New("cannot encode check request")
		}
	}
	method := http.MethodGet
	if value != nil {
		method = http.MethodPost
	}
	contentType := "application/json"
	if stream {
		header := make([]byte, 5)
		binary.BigEndian.PutUint32(header[1:], uint32(len(data)))
		data = append(header, data...)
		contentType = "application/connect+json"
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(data))
	if err != nil {
		return 0, nil, nil, errors.New("cannot create check request")
	}
	req.Header.Set("Content-Type", contentType)
	if stream {
		req.Header.Set("Connect-Protocol-Version", "1")
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, nil, errors.New("pgconsole HTTP check failed")
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024+1))
	if err != nil || len(body) > 1024*1024 {
		return 0, nil, nil, errors.New("invalid pgconsole response")
	}
	return resp.StatusCode, body, resp.Header, nil
}

func check(ctx context.Context, base string, login credentials) error {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	defer transport.CloseIdleConnections()
	c := checker{base: base, client: &http.Client{Transport: transport, Timeout: 40 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}}
	status, body, _, err := c.request(ctx, "/api/auth/session", nil, false)
	var session struct {
		AuthEnabled bool            `json:"authEnabled"`
		User        json.RawMessage `json:"user"`
	}
	if err != nil || status != 200 || json.Unmarshal(body, &session) != nil || !session.AuthEnabled || string(session.User) != "null" {
		return errors.New("pgconsole must require authentication")
	}
	connection := "/connection.v1.ConnectionService/GetConnection"
	if status, _, _, err = c.request(ctx, connection, map[string]string{"id": "job_hunter"}, false); err != nil || status != 401 {
		return errors.New("anonymous database access was not rejected")
	}
	if status, _, _, err = c.request(ctx, "/api/auth/login", map[string]string{"email": login.Email, "password": "deliberately-wrong"}, false); err != nil || status != 401 {
		return errors.New("wrong-password login was not rejected")
	}
	status, _, headers, err := c.request(ctx, "/api/auth/login", map[string]string{"email": login.Email, "password": login.Password}, false)
	if err != nil || status != 200 {
		return errors.New("pgconsole login failed")
	}
	response := http.Response{Header: headers}
	for _, cookie := range response.Cookies() {
		if cookie.Secure && cookie.HttpOnly && cookie.SameSite == http.SameSiteLaxMode {
			c.cookie = cookie.Name + "=" + cookie.Value
			break
		}
	}
	if c.cookie == "" {
		return errors.New("pgconsole session cookie lacks required security flags")
	}
	defer func() { _, _, _, _ = c.request(ctx, "/api/auth/logout", map[string]string{}, false) }()
	if status, _, _, err = c.request(ctx, connection, map[string]string{"id": "job_hunter"}, false); err != nil || status != 200 {
		return errors.New("authenticated database access failed")
	}
	// This verifies privileges without writing production rows or executing DDL.
	sql := `SELECT current_user,
  has_table_privilege(current_user, 'public.jobs', 'SELECT')::text AS jobs_read,
  has_table_privilege(current_user, 'public.applications', 'SELECT')::text AS applications_read,
  (EXISTS (SELECT FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
    WHERE n.nspname='public' AND c.relkind IN ('r','p','v','m','f')
      AND has_table_privilege(current_user,c.oid,'INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')))::text AS public_write,
  has_table_privilege(current_user, 'public.schema_migrations', 'SELECT')::text AS migrations_read,
  has_schema_privilege(current_user, 'public', 'CREATE')::text AS schema_create,
  has_database_privilege(current_user, current_database(), 'CREATE,TEMP')::text AS database_create_temp,
  (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)::text AS administrator,
  (EXISTS (SELECT FROM pg_auth_members WHERE member=current_user::regrole))::text AS role_member,
  current_setting('default_transaction_read_only') AS default_read_only,
  (SELECT count(*)::text FROM public.jobs) AS job_count,
  (SELECT count(*)::text FROM public.applications) AS application_count
FROM pg_roles WHERE rolname=current_user`
	status, body, _, err = c.request(ctx, "/query.v1.QueryService/ExecuteSQL", map[string]string{"connectionId": "job_hunter", "sql": sql}, true)
	if err != nil || status != 200 {
		return errors.New("authenticated read-only SQL failed")
	}
	rows, err := queryRows(body)
	expected := []string{accountName, "true", "true", "false", "false", "false", "false", "false", "false", "on"}
	if err != nil || len(rows) != 1 || len(rows[0]) != 12 {
		return errors.New("unexpected read-only SQL response")
	}
	for i, value := range expected {
		if rows[0][i] != value {
			return fmt.Errorf("unexpected database identity or permissions (column %d)", i+1)
		}
	}
	status, _, _, err = c.request(ctx, "/api/auth/logout", map[string]string{}, false)
	if err != nil || status != 200 {
		return errors.New("pgconsole logout failed")
	}
	c.cookie = ""
	if status, _, _, err = c.request(ctx, connection, map[string]string{"id": "job_hunter"}, false); err != nil || status != 401 {
		return errors.New("database access after logout was not rejected")
	}
	return nil
}

func queryRows(body []byte) ([][]string, error) {
	var rows [][]string
	for len(body) > 0 {
		if len(body) < 5 {
			return nil, errors.New("truncated SQL frame")
		}
		flags := body[0]
		size := int(binary.BigEndian.Uint32(body[1:5]))
		if size > len(body)-5 || (flags != 0 && flags != 2) {
			return nil, errors.New("invalid SQL frame")
		}
		var frame struct {
			Error json.RawMessage `json:"error"`
			Rows  []struct {
				Values []string `json:"values"`
			} `json:"rows"`
		}
		if json.Unmarshal(body[5:5+size], &frame) != nil || (len(frame.Error) > 0 && strings.TrimSpace(string(frame.Error)) != "null" && string(frame.Error) != `""`) {
			return nil, errors.New("SQL query returned an error")
		}
		for _, row := range frame.Rows {
			rows = append(rows, row.Values)
		}
		body = body[5+size:]
	}
	return rows, nil
}
