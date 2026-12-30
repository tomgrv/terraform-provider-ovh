package provider

// Objects of an MX Plan (/email/mxplan/<service>) or an Exchange (/email/exchange/<org>/service/<service>).
// Both APIs share the same shape under their service path.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
)

const servicePathHelp = "`/email/mxplan/<service>` or `/email/exchange/<organization>/service/<service>`."

type emailState struct {
	ID            json.Number `json:"id"`
	Configured    *bool       `json:"configured"`
	State         string      `json:"state"`
	TaskPendingID int64       `json:"taskPendingId"`
	DisplayName   *string     `json:"displayName"`
	FirstName     *string     `json:"firstName"`
	LastName      *string     `json:"lastName"`
	JobDepartment *string     `json:"jobDepartment"`
}

// waitObject waits for the asynchronous task of an object to end.
func (c *client) waitObject(ctx context.Context, path string) error {
	return c.wait(ctx, path, func() (bool, error) {
		var s emailState
		err := c.get(ctx, path, &s)
		return err == nil && s.TaskPendingID == 0 && s.State == "ok", err
	})
}

func (c *client) listed(ctx context.Context, path, value string) (bool, error) {
	var list []string
	err := c.get(ctx, path, &list)
	return containsFold(list, value), err
}

// deleteObject deletes an object and its content, and waits until it is no longer listed.
func (c *client) deleteObject(ctx context.Context, servicePath, collection, email string) error {
	all := join(servicePath, collection)
	there, err := c.listed(ctx, all, email)
	if notFound(err) || (err == nil && !there) {
		return nil
	}
	if err != nil {
		return err
	}
	// Asked once: the deletion is a task, and the object stays listed until it ends.
	if err := c.call(ctx, http.MethodDelete, join(all, email), nil, nil); err != nil && !notFound(err) {
		return err
	}
	return c.wait(ctx, "deletion of "+email, func() (bool, error) {
		there, err := c.listed(ctx, all, email)
		return err == nil && !there, err
	})
}

func (c *client) accountID(ctx context.Context, servicePath, email string) (int64, error) {
	var s emailState
	if err := c.get(ctx, join(servicePath, "account", email), &s); err != nil {
		return 0, err
	}
	id, err := s.ID.Int64()
	if err != nil {
		return 0, fmt.Errorf("account %s has no id", email)
	}
	return id, nil
}

// relationKeys maps a relation to the body field that names the account.
var relationKeys = map[string]string{"fullAccess": "allowedAccountId", "sendAs": "allowAccountId", "member/account": "memberAccountId"}

func (c *client) granted(ctx context.Context, relationPath string, id int64) (bool, error) {
	var ids []int64
	err := c.get(ctx, relationPath, &ids)
	return slices.Contains(ids, id), err
}

func (c *client) grant(ctx context.Context, objectPath, relation string, id int64) error {
	p := objectPath + "/" + relation
	ok, err := c.granted(ctx, p, id)
	if err != nil || ok {
		return err
	}
	if err := c.call(ctx, http.MethodPost, p, map[string]any{relationKeys[relation]: id}, nil); err != nil {
		return err
	}
	return c.waitObject(ctx, objectPath)
}

func (c *client) revoke(ctx context.Context, objectPath, relation string, id int64) error {
	p := objectPath + "/" + relation
	ok, err := c.granted(ctx, p, id)
	if notFound(err) || (err == nil && !ok) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := c.call(ctx, http.MethodDelete, fmt.Sprintf("%s/%d", p, id), nil, nil); err != nil && !notFound(err) {
		return err
	}
	return c.waitObject(ctx, objectPath)
}

// drifted returns settings with the values OVHcloud holds, or settings unchanged when they match.
func drifted(settings string, remote map[string]any) (string, error) {
	var want map[string]any
	if err := json.Unmarshal([]byte(settings), &want); err != nil {
		return "", fmt.Errorf("settings must be a JSON object: %w", err)
	}
	same := true
	for k, v := range want {
		if r, ok := remote[k]; ok && !reflect.DeepEqual(r, v) {
			want[k], same = r, false
		}
	}
	if same {
		return settings, nil
	}
	out, err := json.Marshal(want)
	return string(out), err
}

func splitEmail(email string) (string, string, error) {
	login, domain, ok := strings.Cut(email, "@")
	if !ok || login == "" || domain == "" {
		return "", "", fmt.Errorf("%q is not an email address", email)
	}
	return login, domain, nil
}
