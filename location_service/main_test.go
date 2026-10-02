package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
)

type fakeLocationStore struct {
	updated         bool
	location        partnerLocation
	err             error
	errorsRemaining int
	upsertCallCount int
}

func (store *fakeLocationStore) Upsert(_ context.Context, location partnerLocation) (bool, error) {
	store.upsertCallCount++
	store.location = location
	if store.errorsRemaining > 0 {
		store.errorsRemaining--
		return false, store.err
	}
	return store.updated, nil
}

type fakeMessageReader struct {
	message               kafka.Message
	fetched               bool
	fetchErrorsRemaining  int
	commitErrorsRemaining int
	commits               int
	onCommit              func()
}

func (reader *fakeMessageReader) FetchMessage(ctx context.Context) (kafka.Message, error) {
	if reader.fetchErrorsRemaining > 0 {
		reader.fetchErrorsRemaining--
		return kafka.Message{}, errors.New("Kafka temporarily unavailable")
	}
	if !reader.fetched {
		reader.fetched = true
		return reader.message, nil
	}
	<-ctx.Done()
	return kafka.Message{}, ctx.Err()
}

func (reader *fakeMessageReader) CommitMessages(_ context.Context, messages ...kafka.Message) error {
	if reader.commitErrorsRemaining > 0 {
		reader.commitErrorsRemaining--
		return errors.New("Kafka commit temporarily unavailable")
	}
	reader.commits += len(messages)
	if reader.onCommit != nil {
		reader.onCommit()
	}
	return nil
}

func TestDecodeLocationChecksKeyAndPayload(t *testing.T) {
	partnerID := "7d047326-3289-4a6e-88db-c35ed10865b2"
	payload, err := json.Marshal(partnerLocation{
		PartnerID: partnerID,
		Latitude:  37.3,
		Longitude: -121.8,
		Timestamp: time.Date(2026, time.October, 1, 20, 0, 0, 123, time.FixedZone("PDT", -7*60*60)),
	})
	if err != nil {
		t.Fatal(err)
	}
	location, err := decodeLocation(kafka.Message{Key: []byte(partnerID), Value: payload})
	if err != nil {
		t.Fatalf("decodeLocation returned error: %v", err)
	}
	if location.PartnerID != partnerID || location.Latitude != 37.3 || location.Longitude != -121.8 {
		t.Fatalf("decoded location = %+v", location)
	}
	if location.Timestamp.Location() != time.UTC {
		t.Fatalf("timestamp location = %v, want UTC", location.Timestamp.Location())
	}
}

func TestDecodeLocationRejectsInvalidData(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		payload string
	}{
		{"key mismatch", "018f6240-3f7d-7cc0-8c8a-001122334455", `{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":1,"longitude":2,"timestamp":"2026-10-01T20:00:00Z"}`},
		{"invalid latitude", "7d047326-3289-4a6e-88db-c35ed10865b2", `{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":91,"longitude":2,"timestamp":"2026-10-01T20:00:00Z"}`},
		{"invalid longitude", "7d047326-3289-4a6e-88db-c35ed10865b2", `{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":1,"longitude":181,"timestamp":"2026-10-01T20:00:00Z"}`},
		{"missing timestamp", "7d047326-3289-4a6e-88db-c35ed10865b2", `{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":1,"longitude":2}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := decodeLocation(kafka.Message{Key: []byte(test.key), Value: []byte(test.payload)}); err == nil {
				t.Fatal("expected invalid location to be rejected")
			}
		})
	}
}

func TestConsumeLocationsCommitsAfterUpsert(t *testing.T) {
	partnerID := "7d047326-3289-4a6e-88db-c35ed10865b2"
	reader := &fakeMessageReader{message: kafka.Message{
		Key:   []byte(partnerID),
		Value: []byte(`{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":37.3,"longitude":-121.8,"timestamp":"2026-10-01T20:00:00Z"}`),
	}}
	store := &fakeLocationStore{updated: true}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader.onCommit = cancel
	if err := consumeLocations(ctx, reader, store); err != nil {
		t.Fatalf("consumeLocations returned error: %v", err)
	}
	if reader.commits != 1 {
		t.Fatalf("commits = %d, want 1", reader.commits)
	}
	if store.location.PartnerID != partnerID {
		t.Fatalf("stored partner ID = %q", store.location.PartnerID)
	}
}

func TestConsumeLocationsCommitsIgnoredStaleUpdate(t *testing.T) {
	partnerID := "7d047326-3289-4a6e-88db-c35ed10865b2"
	reader := &fakeMessageReader{message: kafka.Message{
		Key:   []byte(partnerID),
		Value: []byte(`{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":37.3,"longitude":-121.8,"timestamp":"2026-10-01T20:00:00Z"}`),
	}}
	store := &fakeLocationStore{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader.onCommit = cancel
	if err := consumeLocations(ctx, reader, store); err != nil {
		t.Fatalf("consumeLocations returned error: %v", err)
	}
	if reader.commits != 1 {
		t.Fatalf("commits = %d, want 1 for an ignored stale update", reader.commits)
	}
}

func TestConsumeLocationsRetriesFetchUpsertAndCommitFailures(t *testing.T) {
	partnerID := "7d047326-3289-4a6e-88db-c35ed10865b2"
	reader := &fakeMessageReader{message: kafka.Message{
		Key:   []byte(partnerID),
		Value: []byte(`{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":37.3,"longitude":-121.8,"timestamp":"2026-10-01T20:00:00Z"}`),
	}, fetchErrorsRemaining: 1, commitErrorsRemaining: 1}
	store := &fakeLocationStore{updated: true, err: errors.New("Redis unavailable"), errorsRemaining: 1}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader.onCommit = cancel
	if err := consumeLocations(ctx, reader, store); err != nil {
		t.Fatalf("consumeLocations returned error: %v", err)
	}
	if store.upsertCallCount != 2 {
		t.Fatalf("upsert calls = %d, want 2", store.upsertCallCount)
	}
	if reader.commits != 1 {
		t.Fatalf("successful commits = %d, want 1", reader.commits)
	}
	if reader.fetchErrorsRemaining != 0 || reader.commitErrorsRemaining != 0 {
		t.Fatal("expected both Kafka errors to be retried")
	}
}
