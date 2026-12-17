// Copied into the root of a fresh generated project by TestClusterRecoveryStack.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"example.org/escrow/internal/database"
	"example.org/escrow/internal/events"
	"example.org/escrow/internal/serviceconfig"
	"example.org/escrow/internal/usecase"
	"github.com/ThreeDotsLabs/watermill/message"
	"github.com/drblury/protoflow"
	"github.com/drblury/protoflow/transport/postgres"
)

// Run in two separate processes using different databases. Exercise the
// actual generated clock and subscriptions in the presence of a restored
// receipt, a non-idempotent debit, and a join awaiting its second input.
func TestRecoveryProof(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	url := os.Getenv("DATABASE_URL")
	db, err := database.Open(ctx, url, 4, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	settings := &serviceconfig.Config{Protoflow: protoflow.Config{PubSubSystem: "postgres", PostgresURL: url, PostgresRequireSchema: true, PostgresMaxOpenConns: 5}}
	logic := usecase.NewAppLogic(db)
	logic.Role = "api"
	svc, err := events.Build(ctx, settings, slog.Default(), logic, nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- svc.StartContext(ctx) }()
	defer func() {
		svc.Stop()
		select {
		case err := <-done:
			if events.ShutdownError(err) != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("service shutdown stalled")
		}
	}()
	if err = svc.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	flow := logic.Workflows
	if flow == nil {
		t.Fatal("generated clock missing")
	}
	restored := os.Getenv("PHASE") == "restored"
	callbacks := 0
	charge := func(req context.Context) ([]byte, error) {
		callbacks++
		if _, err := db.Statements(req).ExecContext(req, "UPDATE account SET debit=debit+700"); err != nil {
			return nil, err
		}
		if _, err := flow.StartJoin(req, protoflow.JoinPlan{ID: "order-17", Inputs: []string{"billing", "stock"}, Deadline: time.Now().Add(20 * time.Minute), OnComplete: "dispatch.ready", OnExpire: "dispatch.expired"}); err != nil {
			return nil, err
		}
		if _, err := flow.Arrive(req, "order-17", "stock", json.RawMessage(`{"sku":1}`)); err != nil {
			return nil, err
		}
		if _, err := flow.Schedule(req, protoflow.Timer{ID: "reminder-17", DueAt: time.Now().Add(time.Hour), Topic: "orders.reminder", Payload: []byte(`{"id":17}`)}); err != nil {
			return nil, err
		}
		return []byte("receipt-17"), svc.Publish(req, "orders.paid", message.NewMessage("payment-17", []byte(`{"order":17}`)))
	}
	receipt, replayed, err := svc.PostgresRequest(ctx, "escrow", "payment-17", []byte("debit=700"), charge)
	if err != nil || replayed != restored || string(receipt) != "receipt-17" {
		t.Fatalf("receipt replay=%v restored=%v: %v", replayed, restored, err)
	}
	if _, _, err = svc.PostgresRequest(ctx, "escrow", "payment-17", []byte("debit=702"), charge); !errors.Is(err, postgres.ErrConflict) {
		t.Fatalf("key conflict: %v", err)
	}
	if restored && callbacks != 0 || !restored && callbacks != 1 {
		t.Fatalf("callback count %d", callbacks)
	}
	status, err := flow.Status(ctx, "order-17")
	if err != nil || !slices.Equal(status.Received, []string{"stock"}) || !slices.Equal(status.Missing, []string{"billing"}) {
		t.Fatalf("pending join after backup: %+v %v", status, err)
	}
	reminder, err := flow.Status(ctx, "reminder-17")
	if err != nil || reminder.Fired != 0 {
		t.Fatalf("reminder: %+v %v", reminder, err)
	}
	if !restored {
		return
	}
	for range 2 {
		status, err = flow.Arrive(ctx, "order-17", "billing", json.RawMessage(`{"debit":700}`))
		if err != nil || status.State != "completed" || status.Fired != 1 {
			t.Fatalf("completion: %+v %v", status, err)
		}
	}
	if _, err = flow.Cancel(ctx, reminder.ID, reminder.Revision); err != nil {
		t.Fatal(err)
	}
	var result []byte
	if err = db.QueryRowContext(ctx, "SELECT payload FROM protoflow.messages WHERE topic='dispatch.ready'").Scan(&result); err != nil {
		t.Fatal(err)
	}
	var out protoflow.JoinResult
	if err = json.Unmarshal(result, &out); err != nil || out.ID != "order-17" || string(out.Parts["stock"]) != `{"sku":1}` || string(out.Parts["billing"]) != `{"debit":700}` || len(out.Missing) != 0 {
		t.Fatal("restored join result is incomplete", err)
	}
}
