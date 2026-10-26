// @author Seok Kyun. Choi.
// @since 2026-10-26
package cliutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestExitCode(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"nil", nil, ExitOK},
		{"plain error", errors.New("boom"), ExitFailed},
		{"usage", Usage(errors.New("bad flag")), ExitUsage},
		{"refused", Refused("no", "diskman clean"), ExitRefused},
		{"partial", &Error{Code: CodePartial}, ExitPartial},
		{"wrapped", fmt.Errorf("ctx: %w", Refused("no", "")), ExitRefused},
	}
	for _, tt := range tests {
		if got := ExitCode(tt.err); got != tt.want {
			t.Errorf("%s: ExitCode = %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestWriteErrorEnvelope(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteError(&buf, Refused("삭제는 사람만", "diskman clean"), []string{"w"}); err != nil {
		t.Fatal(err)
	}
	var got struct {
		OK    bool `json:"ok"`
		Error struct {
			Code         string `json:"code"`
			Message      string `json:"message"`
			HumanCommand string `json:"human_command"`
		} `json:"error"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("not one JSON document: %v\n%s", err, buf.String())
	}
	if got.OK || got.Error.Code != "refused" || got.Error.HumanCommand != "diskman clean" || len(got.Warnings) != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestWriteErrorPlainErrorIsFailed(t *testing.T) {
	var buf bytes.Buffer
	_ = WriteError(&buf, errors.New("x"), nil)
	var got struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(buf.Bytes(), &got)
	if got.Error.Code != "failed" {
		t.Errorf("code = %q, want failed", got.Error.Code)
	}
}

func TestWriteOKEnvelope(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteOK(&buf, map[string]int{"n": 1}, nil); err != nil {
		t.Fatal(err)
	}
	var got struct {
		OK   bool           `json:"ok"`
		Data map[string]int `json:"data"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil || !got.OK || got.Data["n"] != 1 {
		t.Errorf("got %+v err %v", got, err)
	}
}
