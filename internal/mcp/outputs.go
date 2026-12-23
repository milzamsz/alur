package mcp

import (
	"encoding/json"
	"log/slog"
)

// Output schemas. A tool that has one promises that its structured result has this shape; the server checks
// every result against it (see Server.toolHandler) and reports a mismatch loudly, so the schema cannot drift
// from the handler. Schemas allow extra properties, so a field can be added without breaking a client that
// validates; a field that is removed or retyped is a contract change and moves the catalog version.
//
// The tools listed here are described so far. The others still return the JSON of their service, with no
// schema: docs/mcp/CONTRACT-MATRIX.md says which.

type m = map[string]any

func obj(required []string, props m) m {
	if required == nil {
		required = []string{}
	}
	return m{"type": "object", "properties": props, "required": required}
}

func arr(item m) m { return m{"type": "array", "items": item} }

var (
	sStr    = m{"type": "string"}
	sInt    = m{"type": "integer"}
	sNum    = m{"type": "number"}
	sBool   = m{"type": "boolean"}
	sUUID   = m{"type": "string", "format": "uuid"}
	sTime   = m{"type": "string", "format": "date-time"}
	sDate   = m{"type": "string", "format": "date"}
	sObject = m{"type": "object"}
)

func nullable(s m) m {
	c := m{}
	for k, v := range s {
		c[k] = v
	}
	c["type"] = []string{s["type"].(string), "null"}
	return c
}

func enum(vals ...string) m { return m{"type": "string", "enum": vals} }

var (
	stateGroups = enum("backlog", "unstarted", "started", "completed", "cancelled")
	priorityOut = enum("urgent", "high", "medium", "low", "none")
	counts      = obj([]string{"total", "open", "by_state_group"}, m{
		"total": sInt, "open": sInt,
		"by_state_group": obj([]string{"backlog", "unstarted", "started", "completed", "cancelled"}, m{
			"backlog": sInt, "unstarted": sInt, "started": sInt, "completed": sInt, "cancelled": sInt,
		}),
	})
	childProgress = obj([]string{"total", "completed"}, m{
		"total": sInt, "completed": sInt, "ratio": sNum,
	})
	workItem = obj(
		[]string{"id", "identifier", "sequence", "project", "project_id", "project_name", "title", "state_id", "state", "state_group",
			"priority", "assignee_ids", "label_ids", "created_by", "created_at", "updated_at", "completed", "page_count", "sub_items_total", "sub_items_done", "criteria_total", "criteria_done"},
		m{
			"id": sUUID, "identifier": sStr, "sequence": sInt, "project": sStr, "project_id": sUUID, "project_name": sStr,
			"title": sStr, "description": sStr, "state_id": sUUID, "state": sStr, "state_group": stateGroups, "priority": priorityOut,
			"cycle_id": nullable(sUUID), "parent_id": nullable(sUUID), "start_date": nullable(sDate), "due_date": nullable(sDate),
			"assignee_ids": arr(sUUID), "label_ids": arr(sUUID), "created_by": sUUID, "created_at": sTime, "updated_at": sTime,
			"completed_at": nullable(sTime), "archived_at": nullable(sTime), "completed": sBool,
			"estimate_point_id": nullable(sUUID), "type_id": nullable(sUUID), "page_count": sInt,
			"sub_items_total": sInt, "sub_items_done": sInt, "criteria_total": sInt, "criteria_done": sInt, "blocked": sBool,
		})
	project = obj(
		[]string{"id", "identifier", "name", "description", "visibility", "archived", "created_at", "work_item_counts"},
		m{
			"id": sUUID, "identifier": sStr, "name": sStr, "description": sStr, "icon": sStr, "visibility": enum("public", "private"),
			"lead_id": nullable(sUUID), "lead_name": sStr, "features": nullable(sObject), "feature_labels": nullable(sObject),
			"archived": sBool, "role": sStr, "cover": sStr, "timezone": sStr, "default_layout": sStr, "created_at": sTime,
			"work_item_counts": counts,
		})
	progress = m{"type": "object", "additionalProperties": sInt}
	workflow = obj([]string{"states", "labels", "cycles", "modules", "members"}, m{
		"states": arr(obj([]string{"id", "name", "state_group", "is_default"}, m{
			"id": sUUID, "name": sStr, "state_group": stateGroups, "color": sStr, "is_default": sBool})),
		"labels": arr(obj([]string{"id", "name"}, m{"id": sUUID, "name": sStr, "color": sStr})),
		"cycles": arr(obj([]string{"id", "name", "status"}, m{
			"id": sUUID, "name": sStr, "description": sStr, "start_date": nullable(sDate), "end_date": nullable(sDate),
			"status": enum("draft", "upcoming", "active", "completed"), "progress": progress})),
		"modules": arr(obj([]string{"id", "name", "status"}, m{
			"id": sUUID, "name": sStr, "description": sStr, "status": sStr, "progress": progress})),
		"members":         arr(obj([]string{"user_id", "email", "role"}, m{"user_id": sUUID, "email": sStr, "name": sStr, "role": sStr})),
		"cycles_enabled":  sBool,
		"modules_enabled": sBool,
	})
	apiError   = obj([]string{"code", "message"}, m{"code": sStr, "message": sStr, "fields": m{"type": "object", "additionalProperties": sStr}})
	batchEntry = obj([]string{"ok"}, m{"ok": sBool, "identifier": sStr, "error": apiError})
)

func withProps(base m, extra m, extraRequired ...string) m {
	props := m{}
	for k, v := range base["properties"].(m) {
		props[k] = v
	}
	for k, v := range extra {
		props[k] = v
	}
	req := append(append([]string{}, base["required"].([]string)...), extraRequired...)
	return obj(req, props)
}

// outputSchemas maps a tool to the schema of its structured result.
var outputSchemas = map[string]m{
	"whoami": obj([]string{"user", "workspace", "access", "server"}, m{
		"user":      obj([]string{"id", "email"}, m{"id": sUUID, "email": sStr, "name": sStr}),
		"workspace": sStr, "access": enum("read", "write"),
		"server": obj([]string{"name", "version", "contract_version"}, m{"name": sStr, "version": sStr, "commit": sStr, "contract_version": sStr}),
	}),
	"list_workspaces": obj([]string{"items"}, m{"items": arr(workspace)}),
	"get_workspace":   workspace,
	"list_projects":   obj([]string{"items"}, m{"items": arr(project)}),
	"get_project":     withProps(project, m{"workflow": workflow}, "workflow"),
	"list_work_items": obj([]string{"items", "total", "limit", "offset", "has_more"}, m{
		"items": arr(workItem), "total": sInt, "limit": sInt, "offset": sInt, "has_more": sBool,
		"next_offset": nullable(sInt), "missing": arr(sStr),
	}),
	"get_work_item": withProps(workItem, m{
		"sub_items":      arr(workItem),
		"child_progress": childProgress,
		"relations":      arr(obj([]string{"type", "identifier", "title"}, m{"type": sStr, "identifier": sStr, "title": sStr})),
		"comments": arr(obj([]string{"id", "author_id", "body", "created_at"}, m{
			"id": sUUID, "author_id": sUUID, "body": sStr, "created_at": sTime, "edited_at": nullable(sTime), "reactions": arr(sObject)})),
		"comments_total":      sInt,
		"acceptance_criteria": arr(criterion),
	}, "sub_items", "child_progress", "relations", "comments", "comments_total", "acceptance_criteria"),
	"create_work_item":  workItem,
	"update_work_item":  workItem,
	"create_work_items": obj([]string{"items"}, m{"items": arr(batchEntry)}),
	"update_work_items": obj([]string{"items"}, m{"items": arr(batchEntry)}),

	"add_criteria":     obj([]string{"added", "items"}, m{"added": arr(criterion), "items": arr(criterion)}),
	"update_criterion": criterion,
	"remove_criterion": obj([]string{"removed", "work_item", "criterion_id"}, m{"removed": sBool, "work_item": sStr, "criterion_id": sUUID}),
	"list_templates": obj([]string{"items"}, m{"items": arr(obj([]string{"id", "name", "title", "description", "priority", "updated_at"}, m{
		"id": sUUID, "name": sStr, "title": sStr, "description": sStr, "priority": priorityOut, "updated_at": sTime}))}),

	"link_page":            pageLink,
	"unlink_page":          obj([]string{"unlinked", "work_item", "page_id"}, m{"unlinked": sBool, "work_item": sStr, "page_id": sUUID}),
	"list_work_item_pages": obj([]string{"items"}, m{"items": arr(pageLink)}),
	"list_page_backlinks":  obj([]string{"items"}, m{"items": arr(backlink)}),

	"propose_plan": obj([]string{"proposal_id", "url", "status", "project", "title", "preview"}, m{
		"proposal_id": sUUID, "url": sStr, "status": proposalStatus, "project": sStr, "title": sStr, "preview": arr(proposalOp)}),
	"get_attention": obj([]string{"blocked", "urgent", "overdue", "stale", "unassigned_started"}, m{
		"blocked": attentionGroup, "urgent": attentionGroup, "overdue": attentionGroup, "stale": attentionGroup, "unassigned_started": attentionGroup}),
	"get_proposal": obj([]string{"proposal_id", "url", "status", "project", "title", "decided_by", "decided_at", "preview", "result"}, m{
		"proposal_id": sUUID, "url": sStr, "status": proposalStatus, "project": sStr, "title": sStr, "decided_by": sStr, "decided_at": nullable(sTime),
		"preview": arr(proposalOp), "result": nullable(sObject)}),
}

var (
	attentionItem = obj([]string{"id", "identifier", "sequence", "title", "state", "state_group", "priority", "due_date", "assignee_ids", "updated_at"}, m{
		"id": sUUID, "identifier": sStr, "sequence": sInt, "title": sStr, "state": sStr, "state_group": stateGroups, "priority": priorityOut,
		"due_date": nullable(sDate), "assignee_ids": arr(sUUID), "updated_at": sTime, "blockers": arr(sStr)})
	attentionGroup = obj([]string{"total", "items"}, m{"total": sInt, "items": arr(attentionItem)})
	proposalStatus = enum("proposed", "applied", "rejected")
	proposalOp     = obj([]string{"ref", "kind", "summary", "changes", "depends_on", "stale"}, m{
		"ref": sStr, "kind": sStr, "summary": sStr, "target": sStr, "stale": sBool, "problem": sStr, "depends_on": arr(sStr),
		"changes": arr(obj([]string{"field", "before", "after"}, m{"field": sStr, "before": sStr, "after": sStr})), "op": sObject})
	criterion = obj([]string{"id", "text", "position", "done", "done_by", "done_at", "created_at"}, m{
		"id": sUUID, "text": sStr, "position": sInt, "done": sBool, "done_by": nullable(sUUID), "done_at": nullable(sTime), "created_at": sTime})
	pageLink = obj([]string{"page_id", "title", "project", "archived", "linked_at", "linked_by"}, m{
		"page_id": sUUID, "title": sStr, "project": nullable(sStr), "archived": sBool, "linked_at": sTime, "linked_by": sUUID})
	backlink = obj([]string{"id", "identifier", "title", "state", "state_group", "project"}, m{
		"id": sUUID, "identifier": sStr, "title": sStr, "state": sStr, "state_group": stateGroups, "project": sStr})
)

var workspace = obj([]string{"id", "slug", "name", "role"}, m{"id": sUUID, "slug": sStr, "name": sStr, "role": sStr})

// compiledOutputs are the output schemas, compiled once. A schema that does not compile is a build bug.
var compiledOutputs = func() map[string]*schemaNode {
	out := make(map[string]*schemaNode, len(outputSchemas))
	for name, s := range outputSchemas {
		raw, err := json.Marshal(s)
		if err != nil {
			panic("mcp: output schema of " + name + ": " + err.Error())
		}
		n, err := compileSchema(raw)
		if err != nil {
			panic("mcp: output schema of " + name + ": " + err.Error())
		}
		out[name] = n
	}
	return out
}()

// OnOutputMismatch is called when a tool's result does not match its output schema. The default logs an
// error; the tests replace it with a failure.
var OnOutputMismatch = func(tool string, problems map[string]string) {
	slog.Error("mcp: a tool result does not match its output schema", "tool", tool, "problems", problems)
}

// checkOutput validates a structured result, given as JSON, against the tool's output schema.
func checkOutput(tool string, raw []byte) {
	n, ok := compiledOutputs[tool]
	if !ok {
		return
	}
	x, err := decode(raw)
	if err != nil {
		OnOutputMismatch(tool, map[string]string{"result": "is not valid JSON"})
		return
	}
	fields := map[string]string{}
	n.validateValue("result", x, true, fields, false)
	if len(fields) > 0 {
		OnOutputMismatch(tool, fields)
	}
}
