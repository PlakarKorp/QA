// seed brings a freshly enrolled instance up to the state the e2e suite expects:
// the s3 integration installed, and a self-managed inventory to hang resources
// off. This is the credential-free half of `make seed` -- no gopass, no AWS, no
// Scaleway, no SFTP key.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	api "github.com/PlakarKorp/plakman/api/v1/contract"
	"github.com/PlakarKorp/plakman/client"
	"github.com/PlakarKorp/plakman/model/organization"
	"github.com/google/uuid"
)

func fail(step string, err error) {
	fmt.Printf("FAIL  %s: %v\n", step, err)
	os.Exit(1)
}

func ok(step string, args ...any) {
	fmt.Printf("ok    %s", step)
	if len(args) > 0 {
		fmt.Printf(" (%v)", args[0])
	}
	fmt.Println()
}

func main() {
	parentURL := flag.String("parent", "http://localhost:18081", "core-api URL")
	plakmanURL := flag.String("plakman", "http://localhost:18080", "plakman URL")
	orgName := flag.String("org", "Root organization", "root organization name, as enroll created it")
	email := flag.String("email", "admin@example.com", "admin email")
	password := flag.String("password", "foobar", "admin password")
	invName := flag.String("inventory", "Self-managed inventory", "self-managed inventory name")
	pinned := flag.String("s3-version", "", "install this s3 version instead of the newest the catalog offers")
	mirror := flag.String("packages-repository", "", "point package distribution at this mirror")
	minVersions := flag.Int("retention-min-versions", -1, "set the retention floor; -1 leaves the deployment default (3)")
	flag.Parse()

	parent := client.NewServer(*parentURL)
	plakman := client.NewServer(*plakmanURL)

	// The root organization's id is the parent's: plakman mints its root under
	// the id the badge named, so the parent is the cheapest place to read it.
	// core-api seeds this user in dev mode.
	var login api.LoginResponse
	if err := parent.Client().Endpoint("/api/v1/auth/login/password").Post(struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}{"test@plakar.io", "foobar"}, &login); err != nil {
		fail("log in to parent", err)
	}
	var orgs []api.OrganizationResponse
	if err := parent.Client(client.WithToken(login.Token)).Endpoint("/api/v1/account/organizations").Get(&orgs); err != nil {
		fail("read organization from parent", err)
	}
	// The parent's user has organizations of its own besides the one enrolled.
	var orgID uuid.UUID
	for _, o := range orgs {
		if o.Name == *orgName {
			orgID = o.Id
		}
	}
	if orgID == uuid.Nil {
		fail("read organization from parent", errors.New("parent has no "+*orgName+"; enroll first"))
	}
	ok("root organization", orgID)

	// A login names its organization, hence the <prefix>/<email> account form.
	account := organization.IDPrefix(orgID) + "/" + *email
	flow := client.NewLoginFlow(plakman.Client())
	if err := flow.Login(api.LoginPasswordRequest{Account: account, Password: *password}); err != nil {
		fail("login as "+account, err)
	}
	for !flow.State().IsFinal() {
		time.Sleep(10 * time.Millisecond)
	}
	if flow.State().Token == "" {
		fail("login as "+account, errors.New("login produced no token"))
	}
	ok("logged in", account)

	var badge api.TokenResponse
	if err := plakman.Client(client.WithToken(flow.State().Token)).
		Endpoint("/api/v1/auth/badge").
		Post(api.BadgeRequest{OrganizationId: orgID, Role: "owner"}, &badge); err != nil {
		fail("owner badge", err)
	}
	c := plakman.Client(client.WithToken(badge.Token))
	ok("owner badge")

	settings := "/api/v1/account/organizations/" + orgID.String() + "/settings/"
	if err := c.Endpoint(settings+"public_url").Call("PUT", map[string]string{"url": *plakmanURL}, nil); err != nil {
		fail("set public URL", err)
	}
	for _, name := range []string{"oauth_server", "sso_login"} {
		if err := c.Endpoint(settings+name).Call("PUT", map[string]bool{"enabled": true}, nil); err != nil {
			fail("turn "+name+" on", err)
		}
	}
	ok("public URL, OAuth server and single sign-on on", *plakmanURL)

	// The retention floor is a deployment policy, and it decides what a prune
	// is allowed to remove: at the default of 3 restore points per source, a
	// scenario that takes a source to one snapshot cannot prune anything. A QA
	// instance states the floor its scenarios assume rather than inheriting one.
	if *minVersions >= 0 {
		// Organization-scoped, unlike packages: the floor is a guarantee an
		// organization makes, so it is written under the organization.
		if err := c.Endpoint("/api/v1/account/organizations/"+orgID.String()+"/settings/retention").
			Call("PUT", map[string]int{"min_versions": *minVersions}, nil); err != nil {
			fail("set retention floor", err)
		}
		ok("retention floor", *minVersions)
	}

	// Point package distribution at the mirror before touching the catalog:
	// the setting replaces both the index and the plugin feed, so the catalog
	// we then read is the mirror's.
	if *mirror != "" {
		if err := c.Endpoint("/api/v1/settings/packages").
			Call("PUT", map[string]string{"repository_url": *mirror}, nil); err != nil {
			fail("set packages repository", err)
		}
		ok("packages repository", *mirror)
	}

	// The catalog is refreshed in the background after boot, so the integration
	// we want may simply not be listed yet.
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if err := installIntegration(c, "s3", *pinned); err == nil {
			ok("s3 integration installed")
			break
		} else if time.Now().After(deadline) {
			fail("install s3 integration", err)
		}
		time.Sleep(2 * time.Second)
	}

	inventoryPath := "/api/v1/account/organizations/" + orgID.String() + "/inventories"
	var page api.PaginatedResponse[api.InventoryListResult]
	if err := c.EndpointWithLimitOffset(inventoryPath, 500, 0).Get(&page); err != nil {
		fail("list inventories", err)
	}
	var invID uuid.UUID
	for _, inv := range page.Items {
		if inv.Name == *invName {
			invID = inv.ID
			ok("self-managed inventory already present", invID)
		}
	}
	if invID == uuid.Nil {
		var created api.InventoryCreateResponse
		if err := c.Endpoint(inventoryPath+"/self-managed").Post(api.InventorySelfManagedCreate{
			InventoryCreateRequest: api.InventoryCreateRequest{Name: *invName},
		}, &created); err != nil {
			fail("create self-managed inventory", err)
		}
		invID = created.ID
		ok("self-managed inventory created", invID)
	}

	// The connector is never driven; its endpoint and credentials are placeholders.
	urnID := seedResource(c, invID, "qa-bucket")
	seedConnector(c, orgID, urnID, "qa-store")

	fmt.Println("\nPASS  instance seeded (credential-free profile)")
}

func seedResource(c *client.Client, invID uuid.UUID, name string) uuid.UUID {
	path := "/api/v1/inventories/" + invID.String() + "/resources"
	var page api.PaginatedResponse[api.ResourceEntry]
	if err := c.EndpointWithLimitOffset(path, 100, 0).Get(&page); err != nil {
		fail("list resources", err)
	}
	for _, r := range page.Items {
		if r.Name == name {
			ok("resource already present", r.URNID)
			return r.URNID
		}
	}
	var res api.ResourceEntry
	if err := c.Endpoint(path).Post(api.InventoryEntry{
		URN: "urn:qa:" + name, Name: name, Class: "object-storage", SubClass: "s3", Service: "s3",
		Endpoints: []api.ResourceHostEndpoint{{Endpoint: "127.0.0.1"}},
	}, &res); err != nil {
		fail("add resource", err)
	}
	ok("resource added", res.URNID)
	return res.URNID
}

func seedConnector(c *client.Client, orgID, urnID uuid.UUID, name string) {
	path := "/api/v1/account/organizations/" + orgID.String() + "/connectors"
	var page api.PaginatedResponse[struct{}]
	// search narrows the 50-row page to ours.
	if err := c.EndpointWithLimitOffset(path+"?type=store&search="+name, 50, 0).Get(&page); err != nil {
		fail("list connectors", err)
	}
	if len(page.Items) > 0 {
		ok("store connector already present", name)
		return
	}
	var integrations api.PaginatedResponse[api.GetIntegrationsResponse]
	if err := c.EndpointWithLimitOffset("/api/v1/integrations?type=store", 100, 0).Get(&integrations); err != nil {
		fail("list integrations", err)
	}
	req := api.CreateConnectorRequest{
		Name: name, Type: api.ConnectorStore, Protocol: "s3", URNID: urnID,
		Fields: map[string]api.ConfigurationField{
			"access_key": {Value: "qa"}, "secret_access_key": {Value: "qa"}, "root": {Value: "/qa"},
		},
	}
	for _, i := range integrations.Items {
		if i.Name == "s3" {
			req.Integration.Id = i.Id
		}
	}
	if req.Integration.Id == uuid.Nil {
		fail("add store connector", errors.New("no s3 integration installed for stores"))
	}
	var res api.UpdateConnectorResponse
	if err := c.Endpoint(path).Post(&req, &res); err != nil {
		fail("add store connector", err)
	}
	ok("store connector added", res.ID)
}

var errNotInCatalog = errors.New("not in catalog")

func installIntegration(c *client.Client, name, pinned string) error {
	var catalog api.PaginatedResponse[availableIntegration]
	if err := c.Endpoint("/api/v1/integrations/catalog").Get(&catalog); err != nil {
		return err
	}
	for _, item := range catalog.Items {
		if item.Name != name {
			continue
		}
		// A release gate pins what it installs: the catalog advertises versions
		// that have no published package, so "newest" is not a safe default.
		if pinned != "" && item.Version != pinned {
			continue
		}
		var resp struct {
			ID uuid.UUID `json:"id"`
		}
		err := c.Endpoint("/api/v1/integrations/installed").
			Post(map[string]string{"name": name, "version": item.Version}, &resp)
		if err != nil {
			var httpErr *client.HttpError
			// Already installed is success for a seeder.
			if errors.As(err, &httpErr) && httpErr.Response.StatusCode == 409 {
				return nil
			}
			return err
		}
		return nil
	}
	return fmt.Errorf("%w: %q", errNotInCatalog, name)
}

type availableIntegration struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}
