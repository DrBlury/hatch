package commands

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// A fresh cleanup deadline also allows removal after a canceled read. Never
// delete a product if someone else changed it after creation.
func (r *smokeReport) removeSample(ctx context.Context, a *localAPI, path, tag string, err *error) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if _, dropErr := a.expect(cleanup, "DELETE", path, "", tag, http.StatusNoContent); dropErr != nil {
		*err = errors.Join(*err, fmt.Errorf("could not remove the sample at %s: %w", path, dropErr))
		return
	}
	if _, readErr := a.expect(cleanup, "GET", path, "", "", http.StatusNotFound); readErr != nil {
		*err = errors.Join(*err, fmt.Errorf("verify sample removal: %w", readErr))
		return
	}
	r.Checks = append(r.Checks, "Removed the sample and checked that a new read returns 404")
}

func (r *smokeReport) key(ctx context.Context, a *localAPI) (err error) {
	key := "hatch-smoke-" + rand.Text()
	path := "/kv/" + key
	data := `{"value":"sample","ttl_seconds":60}`
	result, err := a.expect(ctx, "PUT", path, data, "", http.StatusNoContent)
	if err != nil {
		return err
	}
	defer r.removeSample(ctx, a, path, "", &err)
	if r.RequestID, err = a.writeID(result); err != nil {
		return err
	}
	reply, err := a.expect(ctx, "GET", path, "", "", http.StatusOK)
	if err != nil {
		return err
	}
	var item struct{ Key, Value string }
	if json.Unmarshal(reply.body, &item) != nil || item.Key != key || item.Value != "sample" {
		return errors.New("the cache returned a different key or value")
	}
	r.Checks = append(r.Checks, "Wrote and retrieved a temporary key with a 60-second expiry")
	return nil
}

func (r *smokeReport) product(ctx context.Context, a *localAPI) (err error) {
	sku := "smoke-" + rand.Text()
	data := fmt.Sprintf(`{"sku":"%s","title":"Hatch smoke test","price_cents":1299}`, sku)
	result, err := a.expect(ctx, "POST", r.Flow, data, "", http.StatusCreated)
	if err != nil {
		return err
	}
	path, err := result.recordPath(r.Flow)
	if err != nil || a.display(path) != path {
		return errors.New("invalid location for the sample product")
	}
	var record struct {
		Data     struct{ SKU string }
		Revision int
		ID       string
	}
	if tag := result.header.Get("ETag"); tag != `"1"` || json.Unmarshal(result.body, &record) != nil || record.Data.SKU != sku || record.Revision != 1 {
		return fmt.Errorf("could not confirm ownership of %s, leaving the record untouched", path)
	}
	defer r.removeSample(ctx, a, path, `"1"`, &err)
	if r.RequestID, err = a.writeID(result); err != nil {
		return err
	}
	if result.header.Get("Hatch-Event") != "published" {
		return errors.New("the catalog did not confirm event publication")
	}
	reply, err := a.expect(ctx, "GET", path, "", "", http.StatusOK)
	if err != nil {
		return err
	}
	var read struct {
		ID   string
		Data struct {
			SKU   string
			Price int `json:"price_cents"`
		}
	}
	if json.Unmarshal(reply.body, &read) != nil || read.Data.SKU != sku || read.Data.Price != 1299 || read.ID != record.ID || reply.header.Get("ETag") != `"1"` {
		return errors.New("unexpected product value or ETag")
	}
	r.Checks = append(r.Checks, "Created and read a product, verified its ETag and change notification")
	return nil
}
