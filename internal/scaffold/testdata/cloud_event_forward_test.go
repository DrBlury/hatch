package handlers

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/drblury/protoflow"
)

func TestForwardFreshDelivery(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	logger := protoflow.NewSlogServiceLogger(slog.New(slog.DiscardHandler))
	svc, err := protoflow.TryNewService(&protoflow.Config{PubSubSystem: "channel"}, logger, ctx, protoflow.ServiceDependencies{})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if err := RegisterForward(svc); err != nil {
		t.Fatal(err)
	}
	got := make(chan protoflow.Event, 1)
	if err := svc.ConsumeEvents("outgoing", func(ctx context.Context, e protoflow.Event) error {
		if protoflow.CorrelationIDFromContext(ctx) != "request-011" {
			t.Errorf("missing context correlation")
		}
		select {
		case got <- e:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- svc.StartContext(ctx) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	if err := svc.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}

	encoded := "aGVsbG8="
	typ := "application/octet-stream"
	in := protoflow.NewCloudEvent("incoming", "urn:probe", nil).WithSubject("subject").WithDataSchema("https://example.org/schema")
	in.DataBase64 = &encoded
	in.DataContentType = &typ
	protoflow.SetAttempt(&in, 6)
	protoflow.SetMaxAttempts(&in, 33)
	protoflow.SetDeadLetter(&in, true)
	protoflow.SetDelayMs(&in, 100)
	protoflow.SetCorrelationID(&in, "request-011")
	protoflow.SetTraceID(&in, "trace-1")
	protoflow.SetParentID(&in, "parent-1")
	if err := svc.PublishEvent(ctx, in); err != nil {
		t.Fatal(err)
	}

	select {
	case out := <-got:
		if out.ID == "" || out.ID == in.ID || out.Type != "outgoing" || out.Source != "urn:hatch:forward" {
			t.Errorf("wrong envelope: %+v", out)
		}
		if protoflow.GetAttempt(out) != 1 || protoflow.GetMaxAttempts(out) == 33 || protoflow.IsDeadLetter(out) || protoflow.GetDelayMs(out) != 0 {
			t.Errorf("delivery state leaked: %+v", out.Extensions)
		}
		if protoflow.GetTraceID(out) != "trace-1" || protoflow.GetParentID(out) != "parent-1" || protoflow.GetCorrelationID(out) != "request-011" {
			t.Errorf("lost tracing: %+v", out.Extensions)
		}
		if out.DataBase64 == nil || *out.DataBase64 != encoded || out.DataContentType == nil || *out.DataContentType != typ ||
			out.Subject == nil || *out.Subject != "subject" || out.DataSchema == nil || *out.DataSchema != "https://example.org/schema" {
			t.Errorf("binary data or attributes changed: %+v", out)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
