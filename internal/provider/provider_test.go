package provider

// Acceptance tests against a fake OVHcloud API: no account, no network. Run with TF_ACC=1.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

type obj = map[string]any

// fake holds an MX Plan with its accounts and a Zimbra platform, in memory.
type fake struct {
	sync.Mutex
	accounts           map[string]obj // email => account
	aliases            map[string][]string
	rights             map[string][]int64 // <email>/<relation>
	zimbra             map[string][]obj   // collection => objects
	passwords, deleted []string
}

func newFake() *fake {
	account := func(id int, configured bool) obj {
		return obj{"id": id, "configured": configured, "state": "ok", "taskPendingId": 0}
	}
	return &fake{
		accounts: map[string]obj{"free1@x.invalid": account(1, false), "boss@example.org": account(2, true)},
		aliases:  map[string][]string{}, rights: map[string][]int64{},
		zimbra: map[string][]obj{"slot": {{"id": "s1", "currentState": obj{"domainPromotionLink": "example.org"}}}},
	}
}

func reply(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	defer f.Unlock()
	var body obj
	if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
		_ = json.Unmarshal(raw, &body)
	}
	path := strings.TrimPrefix(r.URL.Path, "/1.0")
	notFound := func() { w.WriteHeader(404); reply(w, obj{"message": "not found " + path}) }
	p := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "/auth/time":
		reply(w, time.Now().Unix())
	case path == "/email/mxplan":
		reply(w, []string{"mxplan-1"})
	case path == "/email/mxplan/mxplan-1/domain":
		reply(w, []string{"example.org"})
	case strings.HasPrefix(path, "/email/mxplan/mxplan-1/account"):
		f.mxplan(w, r.Method, p[3:], body, notFound)
	case strings.HasPrefix(path, "/v2/zimbra/platform"):
		f.platform(w, r.Method, p[3:], body, notFound)
	default:
		notFound()
	}
}

// p is "account", then the address and what follows it.
func (f *fake) mxplan(w http.ResponseWriter, method string, p []string, body obj, notFound func()) {
	if len(p) == 1 {
		list := []string{}
		for email := range f.accounts {
			list = append(list, email)
		}
		slices.Sort(list)
		reply(w, list)
		return
	}
	email := p[1]
	account, ok := f.accounts[email]
	if !ok {
		notFound()
		return
	}
	switch {
	case len(p) == 2 && method == "GET":
		reply(w, account)
	case len(p) == 2 && method == "PUT":
		for k, v := range body {
			if k != "login" && k != "domain" {
				account[k] = v
			}
		}
		if login, ok := body["login"]; ok {
			delete(f.accounts, email)
			account["configured"] = true
			f.accounts[fmt.Sprintf("%s@%s", login, body["domain"])] = account
		}
	case len(p) == 2 && method == "DELETE":
		delete(f.accounts, email)
		f.deleted = append(f.deleted, email)
	case p[2] == "changePassword":
		f.passwords = append(f.passwords, email)
	case p[2] == "alias" && method == "GET":
		reply(w, append([]string{}, f.aliases[email]...))
	case p[2] == "alias" && method == "POST":
		f.aliases[email] = append(f.aliases[email], body["alias"].(string))
	case p[2] == "alias" && method == "DELETE":
		f.aliases[email] = slices.DeleteFunc(f.aliases[email], func(a string) bool { return a == p[3] })
	default:
		key := email + "/" + p[2]
		switch method {
		case "GET":
			reply(w, append([]int64{}, f.rights[key]...))
		case "POST":
			for _, v := range body {
				f.rights[key] = append(f.rights[key], int64(v.(float64)))
			}
		case "DELETE":
			f.rights[key] = slices.DeleteFunc(f.rights[key], func(id int64) bool { return fmt.Sprint(id) == p[3] })
		}
	}
}

// p is empty, or platform id, collection and id.
func (f *fake) platform(w http.ResponseWriter, method string, p []string, body obj, notFound func()) {
	if len(p) == 0 {
		reply(w, []obj{{"id": "p1"}})
		return
	}
	collection := p[1]
	if method == "POST" {
		spec := body["targetSpec"].(obj)
		o := obj{"id": fmt.Sprintf("%s%d", collection, len(f.zimbra[collection])+1), "resourceStatus": "READY", "checksum": "c", "targetSpec": spec, "currentState": obj{}}
		f.zimbra[collection] = append(f.zimbra[collection], o)
		reply(w, o)
		return
	}
	if len(p) == 2 {
		reply(w, append([]obj{}, f.zimbra[collection]...))
		return
	}
	i := slices.IndexFunc(f.zimbra[collection], func(o obj) bool { return o["id"] == p[2] })
	if i < 0 {
		notFound()
		return
	}
	switch method {
	case "GET":
		reply(w, f.zimbra[collection][i])
	case "PUT":
		f.zimbra[collection][i]["targetSpec"] = body["targetSpec"]
	case "DELETE":
		f.deleted = append(f.deleted, p[2])
		f.zimbra[collection] = slices.Delete(f.zimbra[collection], i, i+1)
	}
}

func run(t *testing.T, f *fake, steps ...resource.TestStep) {
	t.Helper()
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	config := fmt.Sprintf(`
provider "ovhx" {
  endpoint           = "%s/1.0"
  application_key    = "k"
  application_secret = "s"
  consumer_key       = "c"
}
`, server.URL)
	for i := range steps {
		if steps[i].Config != "" {
			steps[i].Config = config + steps[i].Config
		}
	}
	resource.Test(t, resource.TestCase{
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"ovhx": providerserver.NewProtocol6WithError(&ovhxProvider{version: "test", poll: time.Millisecond}),
		},
		Steps: steps,
	})
}

const mail = `
data "ovhx_mxplan_service" "mail" {
  domain = "example.org"
}

resource "ovhx_email_account" "jane" {
  service_path = data.ovhx_mxplan_service.mail.service_path
  email        = "%[1]s@example.org"
  display_name = "Jane"
  password     = "Secret-password-1"
}

resource "ovhx_email_alias" "jane" {
  service_path = ovhx_email_account.jane.service_path
  email        = ovhx_email_account.jane.email
  alias        = "j@example.org"
}

resource "ovhx_email_permission" "boss" {
  service_path  = ovhx_email_account.jane.service_path
  collection    = "account"
  address       = "boss@example.org"
  relation      = "fullAccess"
  account_email = ovhx_email_account.jane.email
}
`

func TestAccMail(t *testing.T) {
	f := newFake()
	run(t, f,
		resource.TestStep{
			Config: fmt.Sprintf(mail, "jane"),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("ovhx_email_permission.boss", "account_id", "1"),
			),
		},
		// Rename: same account, content kept, nothing deleted.
		resource.TestStep{
			Config: fmt.Sprintf(mail, "jane.doe"),
			Check: resource.ComposeTestCheckFunc(func(_ *terraform.State) error {
				if _, ok := f.accounts["jane.doe@example.org"]; !ok || len(f.deleted) != 0 || len(f.passwords) != 1 {
					return fmt.Errorf("rename: accounts %v deleted %v passwords %v", f.accounts, f.deleted, f.passwords)
				}
				return nil
			}),
		},
	)
	if !slices.Equal(f.deleted, []string{"jane.doe@example.org"}) || len(f.rights["boss@example.org/fullAccess"]) != 0 {
		t.Fatalf("destroy: deleted %v, rights %v", f.deleted, f.rights)
	}
}

func TestAccMailAdopt(t *testing.T) {
	f := newFake()
	run(t, f, resource.TestStep{
		Config: `
resource "ovhx_email_account" "boss" {
  service_path = "/email/mxplan/mxplan-1"
  email        = "boss@example.org"
  password     = "Secret-password-1"
}`,
		Check: func(_ *terraform.State) error {
			if len(f.passwords) != 0 || len(f.accounts) != 2 {
				return fmt.Errorf("adoption changed the account: %v %v", f.passwords, f.accounts)
			}
			return nil
		},
	})
}

func TestAccZimbra(t *testing.T) {
	f := newFake()
	config := `
resource "ovhx_zimbra_organization" "mail" {
  name  = "mail"
  label = "mail"
}

resource "ovhx_zimbra_domain" "mail" {
  organization_id = ovhx_zimbra_organization.mail.id
  name            = "example.org"
}

resource "ovhx_zimbra_account" "noreply" {
  email        = "noreply@${ovhx_zimbra_domain.mail.name}"
  slot_domain  = "example.org"
  display_name = "%s"
  password     = "Secret-password-1!"
}
`
	run(t, f,
		resource.TestStep{Config: fmt.Sprintf(config, "Robot"), Check: resource.TestCheckResourceAttr("ovhx_zimbra_account.noreply", "slot_id", "s1")},
		resource.TestStep{Config: fmt.Sprintf(config, "Automate"), Check: resource.TestCheckResourceAttr("ovhx_zimbra_account.noreply", "display_name", "Automate")},
	)
	if len(f.deleted) != 3 {
		t.Fatalf("destroy left objects: deleted %v", f.deleted)
	}
}

func TestAccAPICall(t *testing.T) {
	f := newFake()
	run(t, f,
		resource.TestStep{
			Config:      "resource \"ovhx_api_call\" \"x\" {\n method = \"DELETE\"\n path = \"/email/mxplan/mxplan-1/account/boss@example.org\"\n}",
			ExpectError: regexp.MustCompile("allow_destructive"),
		},
		resource.TestStep{
			Config: `
resource "ovhx_api_call" "gone" {
  method            = "DELETE"
  path              = "/domain/zone/example.org/record/1"
  allow_destructive = true
  ignore_not_found  = true
}
data "ovhx_api_call" "services" {
  path = "/email/mxplan"
}`,
			Check: resource.TestCheckResourceAttr("data.ovhx_api_call.services", "response", `["mxplan-1"]`),
		},
	)
}

func TestDrifted(t *testing.T) {
	got, err := drifted(`{"displayName":"a","quota":1}`, map[string]any{"displayName": "b", "quota": float64(1)})
	if err != nil || got != `{"displayName":"b","quota":1}` {
		t.Fatal(got, err)
	}
}
