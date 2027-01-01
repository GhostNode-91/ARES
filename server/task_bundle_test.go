package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
)

func TestTaskBundleEncryptRoundTrip(t *testing.T) {
	tr := &db.TaskTransfer{
		Format: db.TaskTransferFormat, Version: db.TaskTransferVersion,
		ExportedAt: time.Now().UTC(),
		Task:       db.TransferTask{Description: "test target", Goal: "goal"},
		Scope:      json.RawMessage(`[]`), Assets: json.RawMessage(`[]`),
		Nodes: json.RawMessage(`[]`), Edges: json.RawMessage(`[]`),
		Anchors: json.RawMessage(`[]`), Findings: json.RawMessage(`[]`),
	}
	raw, _ := json.Marshal(tr)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("bundle.json")
	_, _ = f.Write(raw)
	_ = zw.Close()
	enc, err := taskBundleEncrypt(buf.Bytes(), "secret-pass")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(enc, buf.Bytes()) {
		t.Fatal("encrypted bundle equals plaintext")
	}
	if _, _, err := taskBundleDecode(enc, "wrong"); err == nil {
		t.Fatal("wrong passphrase decoded the bundle")
	}
	got, _, err := taskBundleDecode(enc, "secret-pass")
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Format != db.TaskTransferFormat || got.Task.Description != "test target" {
		t.Fatalf("decoded bundle = %+v", got)
	}
}
