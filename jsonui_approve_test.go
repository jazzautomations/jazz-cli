package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestJSONUIMachineApprove(t *testing.T) {
	for _, tc := range []struct {
		name     string
		decision string
		want     Approval
		feedback string
	}{
		{"allow", "allow", Allow, ""},
		{"allow_always", "allow_always", AllowAlways, ""},
		{"deny_feedback", "deny", Deny, "não apague"},
		{"unknown_denies", "talvez", Deny, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := strings.NewReader(`{"type":"permission_response","id":"ap1","decision":"` + tc.decision + `","feedback":"` + tc.feedback + `"}` + "\n")
			var out bytes.Buffer
			j := NewJSONUI(&out, true)
			j.approveIn = in
			got, fb := j.Approve(context.Background(), "bash", "rm x", "apaga arquivo")
			if got != tc.want || fb != tc.feedback {
				t.Fatalf("Approve = %v/%q, queria %v/%q", got, fb, tc.want, tc.feedback)
			}
			var kinds []string
			for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
				var m map[string]any
				if json.Unmarshal([]byte(line), &m) == nil {
					kinds = append(kinds, m["type"].(string))
				}
			}
			if len(kinds) != 2 || kinds[0] != "permission_request" || kinds[1] != "permission_result" {
				t.Fatalf("eventos %v", kinds)
			}
		})
	}
}

func TestJSONUIMachineApproveEOFDenies(t *testing.T) {
	var out bytes.Buffer
	j := NewJSONUI(&out, true)
	j.approveIn = strings.NewReader("")
	got, _ := j.Approve(context.Background(), "bash", "rm x", "apaga arquivo")
	if got != Deny {
		t.Fatalf("EOF aprovou: %v", got)
	}
}

func TestJSONUIHeadlessStillDeniesWithoutApprovalInput(t *testing.T) {
	var out bytes.Buffer
	j := NewJSONUI(&out, true)
	got, _ := j.Approve(context.Background(), "bash", "rm x", "apaga arquivo")
	if got != Deny {
		t.Fatalf("sem canal aprovou: %v", got)
	}
}
