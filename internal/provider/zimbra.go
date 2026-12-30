package provider

// Zimbra platform of the OVHcloud account (APIv2).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const zimbraRoot = "/v2/zimbra/platform"

type zimbraSpec struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	FirstName   string `json:"firstName"`
	LastName    string `json:"lastName"`
}

type zimbraObject struct {
	ID             string         `json:"id"`
	ResourceStatus string         `json:"resourceStatus"`
	Checksum       string         `json:"checksum"`
	TargetSpec     map[string]any `json:"targetSpec"`
	CurrentState   struct {
		zimbraSpec
		Status            string          `json:"status"`
		OrganizationID    string          `json:"organizationId"`
		SlotID            string          `json:"slotId"`
		Offer             string          `json:"offer"`
		ExpectedDNSConfig json.RawMessage `json:"expectedDNSConfig"`
	} `json:"currentState"`
}

// spec returns a field of the object, from its current state or else from what was asked.
func (o zimbraObject) spec(current, key string) string {
	if current != "" {
		return current
	}
	s, _ := o.TargetSpec[key].(string)
	return s
}

func (o zimbraObject) ownershipCNAME() string {
	var dns struct {
		Ownership struct {
			CNAME string `json:"cname"`
		} `json:"ownership"`
	}
	if o.ResourceStatus == "READY" || json.Unmarshal(o.CurrentState.ExpectedDNSConfig, &dns) != nil {
		return ""
	}
	return dns.Ownership.CNAME
}

// platform returns id, or the only platform of the account.
func (c *client) platform(ctx context.Context, id string) (string, error) {
	if id != "" {
		return id, nil
	}
	all, err := listV2[zimbraObject](ctx, c, zimbraRoot)
	if err != nil {
		return "", err
	}
	if len(all) != 1 {
		return "", fmt.Errorf("the account has %d Zimbra platforms: set platform_id", len(all))
	}
	return all[0].ID, nil
}

func (c *client) findZimbra(ctx context.Context, platform, collection string, match func(zimbraObject) bool) (*zimbraObject, error) {
	all, err := listV2[zimbraObject](ctx, c, join(zimbraRoot, platform, collection))
	for _, o := range all {
		if match(o) {
			return &o, nil
		}
	}
	return nil, err
}

// createZimbra adopts the object that matches, or creates it, and returns its id.
func (c *client) createZimbra(ctx context.Context, platform, collection string, spec map[string]any, match func(zimbraObject) bool) (string, error) {
	found, err := c.findZimbra(ctx, platform, collection, match)
	if err != nil || found != nil {
		if found != nil {
			return found.ID, nil
		}
		return "", err
	}
	var created zimbraObject
	err = c.call(ctx, http.MethodPost, join(zimbraRoot, platform, collection), map[string]any{"targetSpec": spec}, &created)
	return created.ID, err
}

// putZimbra sends the whole targetSpec back, with changes, under the checksum just read.
func (c *client) putZimbra(ctx context.Context, path string, changes map[string]any) error {
	var o zimbraObject
	if err := c.get(ctx, path, &o); err != nil {
		return err
	}
	if o.TargetSpec == nil {
		o.TargetSpec = map[string]any{}
	}
	for k, v := range changes {
		o.TargetSpec[k] = v
	}
	return c.call(ctx, http.MethodPut, path, map[string]any{"checksum": o.Checksum, "targetSpec": o.TargetSpec}, nil)
}

func (c *client) waitReady(ctx context.Context, path string) (zimbraObject, error) {
	var o zimbraObject
	err := c.wait(ctx, path, func() (bool, error) {
		o = zimbraObject{}
		if err := c.get(ctx, path, &o); err != nil {
			return false, err
		}
		if o.ResourceStatus == "ERROR" {
			return false, fmt.Errorf("%s is in error", path)
		}
		return o.ResourceStatus == "READY", nil
	})
	return o, err
}

func (c *client) deleteZimbra(ctx context.Context, path string) error {
	if err := c.call(ctx, http.MethodDelete, path, nil, nil); err != nil {
		if notFound(err) {
			return nil
		}
		return err
	}
	return c.wait(ctx, "deletion of "+path, func() (bool, error) {
		err := c.get(ctx, path, &zimbraObject{})
		if notFound(err) {
			return true, nil
		}
		return false, err
	})
}

// readyDomain asks OVHcloud to check the ownership of a mail domain if needed, and waits until it takes mailboxes.
func (c *client) readyDomain(ctx context.Context, platform, name string) error {
	d, err := c.findZimbra(ctx, platform, "domain", func(o zimbraObject) bool { return strings.EqualFold(o.spec(o.CurrentState.Name, "name"), name) })
	if err != nil {
		return err
	}
	if d == nil {
		return fmt.Errorf("%s is not a domain of the Zimbra platform: create ovhx_zimbra_domain first", name)
	}
	if d.ResourceStatus == "READY" {
		return nil
	}
	path := join(zimbraRoot, platform, "domain", d.ID)
	if cname := d.ownershipCNAME(); cname != "" {
		hint := fmt.Sprintf("OVHcloud waits for this public DNS record: %s.%s CNAME ovh.com.", cname, name)
		body := map[string]any{"checksum": d.Checksum, "targetSpec": map[string]any{"validateOwnership": true}}
		if err := c.call(ctx, http.MethodPut, path, body, nil); err != nil {
			return fmt.Errorf("%s %w", hint, err)
		}
		if _, err := c.waitReady(ctx, path); err != nil {
			return fmt.Errorf("%s %w", hint, err)
		}
		return nil
	}
	_, err = c.waitReady(ctx, path)
	return err
}
