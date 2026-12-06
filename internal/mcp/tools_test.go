package mcp

import (
	"reflect"
	"testing"
)

func TestCallRefusesBadParamsAndUnknownTools(t *testing.T) {
	f := newFixture(t)
	for params, msg := range map[string]string{
		`{}`:                 "invalid params: want {name, arguments}",
		`[1]`:                "invalid params: want {name, arguments}",
		`{"name":"rm_task"}`: "unknown tool: rm_task",
	} {
		a := f.rpc("tools/call", params)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != msg {
			t.Errorf("%s: %+v", params, a.Error)
		}
	}
	if want := []string{"other/invalid", "other/invalid", "other/invalid"}; !reflect.DeepEqual(f.observed, want) {
		t.Fatalf("observed %v", f.observed)
	}
}

func TestCallRefusesArgumentsOutsideTheSchema(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct{ tool, args, msg string }{
		{ToolGetTask, `{"task":7}`, `invalid arguments: json: unknown field "task"`},
		{ToolGetTask, `{"task_id":"7"}`, "invalid arguments: json: cannot unmarshal string into Go struct field taskArgs.task_id of type int64"},
		{ToolGetTask, `{"task_id":-1}`, "task_id must be a positive integer"},
		{ToolReadTranscript, `{"after":-1}`, "after must not be negative"},
		{ToolReadTranscript, `{"limit":201}`, "limit must be from 0 to 200"},
		{ToolReadTranscript, `{"limit":-1}`, "limit must be from 0 to 200"},
		{ToolGetAttachment, `{}`, "attachment_id must be a positive integer"},
	} {
		a := f.rpc("tools/call", `{"name":"`+c.tool+`","arguments":`+c.args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != c.msg {
			t.Errorf("%s %s: %+v", c.tool, c.args, a.Error)
		}
	}
	if f.observed[0] != "get_task/invalid" || f.observed[3] != "read_transcript/invalid" {
		t.Fatalf("observed %v", f.observed)
	}
}
