package ccc

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

var keepAllBeforeArmReceipts = map[string]string{
	"claude/fixture-claude":        "e476bb6e0543243b249c2184ab11c7e3fdae92876ef333983f98cbd847ae3e08",
	"claude/fixture-codex":         "b49e1c27a6aacca4ed48e3540f9910ee80c0beb88a0d755239806fffa23ac28a",
	"claude/fixture-pi":            "3e70fd3fec3c61d381117d22865d75f09f35b48d058547b76d201caa37fa3506",
	"claude/synthetic-branching":   "03f261731938ea635c16952ed0f5343bc39cd29559b50387ba9b2390ce3a1513",
	"claude/synthetic-linear":      "71f12223b3bccac3d22881fc2821f7f77a5312170336e969ed66ac3cb1b88257",
	"claude/synthetic-projected":   "9accf51b3f3d11b97bda034d35f85d44862a08d3e6261e24031ece3b6ba1ecb2",
	"codex/fixture-claude":         "dded3fe0402b52609643f8f0c60ed8a42f2eb27e9029b0c7810cfbf4ae900a15",
	"codex/fixture-codex":          "b4ce4357da671d5690512b2f1fcb34cc2e726a19ae8f05988b27a5e3f12e0d15",
	"codex/fixture-pi":             "cceb7260365658b8b568c39142c5691abffa8dec3719d39ab7939657c8407fb2",
	"codex/synthetic-branching":    "bc117d24478a71031f80beef1d030a8696f9201c08ae4ca7d04e9eb2490c5831",
	"codex/synthetic-linear":       "3b7d9f4bfee1aad5a853fdf90350192fd2244a46ca70a765bffdafe13ec5cb90",
	"codex/synthetic-projected":    "36c451ef522903c71811efc88c17fb7a822cff94b30a83f97a786e4654ca7c2b",
	"omp/fixture-claude":           "3df5cd21f201dbb08c64cacc725243802f14accca1d510c31b299047252ea808",
	"omp/fixture-codex":            "ac70e2cc531166902dfdbfb443448219f09a1b9645b1bb778a19b85b70855096",
	"omp/fixture-pi":               "f89a34450704406b34275a7a37b3ad688cd7886114fbf9e0da6341bfa88d1525",
	"omp/synthetic-branching":      "45af6e8306ddf3e5ff1a4667736102c303e41da19bbb25e1642052da9f7bdc38",
	"omp/synthetic-linear":         "2f4a73b8e4dde7f603095b53817ee6ef59bd9b62afc22c86ce8ac8a4876b160c",
	"omp/synthetic-projected":      "54da564a77891d7921c7defb7fcd32ad4fb00b505e6ba10ea87e7c835c4e83e5",
	"opencode/fixture-claude":      "e3be6b6fc1208ebb92d141b8d3b6f8203fb65ce133bff05ad8f617cdeaa7f7be",
	"opencode/fixture-codex":       "90d9d3e33802e5fdcdc6ecf79a83558b55f0b2f48a2f9ac99b177be573c744bb",
	"opencode/fixture-pi":          "ab6a2866a3f79bb5c04b5616266c12b9c1f768cf1c76ae864b4dd9cae25bfee5",
	"opencode/synthetic-branching": "9f99bc5c78ae2726eb52133c50df3c19d2c9708124876c455f050b6d3996c9d4",
	"opencode/synthetic-linear":    "5e7ab30d4c0ec382553309dad1ad13a2a46d80ec992ab6f6cd5be8a8b40644da",
	"opencode/synthetic-projected": "703b1ec4d039c43433ec172e57d525c2c1369267e192917e61c56c864ba74e43",
	"pi/fixture-claude":            "5bd2b3c9c32d537a02e2501b3ca7d917106d0cde4435fbb6c11329384854cd78",
	"pi/fixture-codex":             "e2e89977a0cc03d392ad2002de443b7a1047200aa500c13a0e279874c0a89ee3",
	"pi/fixture-pi":                "4ffc05df54e2afdc840b759d7780431f5e330becada44e7814a4c540d6081904",
	"pi/synthetic-branching":       "080673f19fd7631ac03889a93b381a172bea7aaa522b7c50cb8a9254c23bc842",
	"pi/synthetic-linear":          "448a3a59054b29bf8283c9b8f204d076bf52e80bee73759693080472beb04500",
	"pi/synthetic-projected":       "39535fb8ae2b4c1776b8ef497183c6bcb4e748f4aadaba24fdd2221fdd4cd37a",
}

var routesAddedAfterTheBeforeArm = map[string]bool{TargetDSH: true, TargetCopilot: true}

func keepAllProbeAt(second int) time.Time {
	return time.Date(2026, 5, 5, 10, 0, second, 0, time.UTC)
}

func keepAllProbeDocuments(t *testing.T) map[string]Conversation {
	t.Helper()
	text := func(ordinal int, role, content, uuid, parent string, second int) Message {
		return Message{
			Ordinal: ordinal, Role: role, Content: content, Dialogue: content,
			DialogueProjected: true, SourceUUID: uuid, SourceParentUUID: parent,
			Timestamp: keepAllProbeAt(second),
		}
	}
	synthetic := func(provider string, msgs ...Message) Conversation {
		return Conversation{
			Source:   SourceIdentity{Provider: provider, SessionID: "probe-source", Cwd: "/work/project", FileModified: keepAllProbeAt(0)},
			Messages: msgs,
		}
	}
	return map[string]Conversation{
		"synthetic-linear": synthetic("claude",
			text(0, "user", "start the build", "u1", "", 0),
			Message{
				Ordinal: 1, Role: "assistant", Dialogue: "running it", DialogueProjected: true,
				SourceUUID: "a2", SourceParentUUID: "u1", Timestamp: keepAllProbeAt(1),
				ToolCalls: []ToolCall{{ToolUseID: "toolu_a", Name: "Bash", InputJSON: `{"command":"true"}`}},
			},
			Message{
				Ordinal: 2, Role: "user", SourceUUID: "r3", SourceParentUUID: "a2", Timestamp: keepAllProbeAt(2),
				ToolResults: []ToolResult{{ToolUseID: "toolu_a", ContentRaw: "ok"}},
			},
			Message{
				Ordinal: 3, Role: "assistant", Dialogue: "one more call", DialogueProjected: true,
				SourceUUID: "a4", SourceParentUUID: "a2", Timestamp: keepAllProbeAt(3),
				ToolCalls: []ToolCall{{Name: "Read", InputJSON: `{"path":"/tmp/x"}`, ResultContent: "from the archive"}},
			},
			text(4, "assistant", "done", "a5", "a4", 4),
		),
		"synthetic-branching": synthetic("claude",
			text(0, "user", "start", "u0", "", 0),
			text(1, "assistant", "on the line", "a1", "u0", 1),
			text(2, "assistant", "left branch", "b2", "u0", 2),
			text(3, "assistant", "the last word", "a3", "a1", 3),
			Message{
				Ordinal: 4, Role: "assistant", Content: "the summary", IsCompactBoundary: true,
				IsSystem: true, SourceUUID: "c4", SourceParentUUID: "a3", Timestamp: keepAllProbeAt(4),
			},
		),
		"synthetic-projected": synthetic("pi",
			Message{
				Ordinal: 0, Role: "assistant", Dialogue: "call", DialogueProjected: true,
				SourceUUID: "a", Timestamp: keepAllProbeAt(0),
				ToolCalls: []ToolCall{{ToolUseID: "toolu_b", Name: "Bash", InputJSON: `{"command":"ls"}`}},
			},
			Message{
				Ordinal: 1, Role: "user", SourceUUID: "r", SourceParentUUID: "a", Timestamp: keepAllProbeAt(1),
				ToolResults: []ToolResult{{ToolUseID: "toolu_b", ContentRaw: "out"}},
			},
			text(2, "assistant", "after the result", "c", "a", 2),
			Message{
				Ordinal: 3, Role: "assistant", Dialogue: "id-less call", DialogueProjected: true,
				SourceUUID: "d", SourceParentUUID: "c", Timestamp: keepAllProbeAt(3),
				ToolCalls: []ToolCall{{Name: "Grep"}},
			},
			Message{
				Ordinal: 4, Role: "user", SourceUUID: "e", SourceParentUUID: "d", Timestamp: keepAllProbeAt(4),
				ToolResults: []ToolResult{{ContentRaw: "id-less output"}},
			},
		),
		"fixture-claude": readFixtureConversation(t, claudeFixtureRef),
		"fixture-pi":     readFixtureConversation(t, piFixtureRef),
		"fixture-codex":  readFixtureConversation(t, codexFixtureRef),
	}
}

func keepAllProbeConvert(route targetRoute, conversation Conversation) (convertedTarget, error) {
	return convertWithBinding(route, conversation, targetConvertInput{
		CLIVersion: "probe", Provider: "probe-provider", Model: "probe-model",
		Agent: "probe-agent", ProviderDetail: "probe", Now: keepAllProbeAt(0),
	})
}

type keepAllProbeRun struct {
	target convertedTarget
	rerun  convertedTarget
}

func keepAllProbeTargets(t *testing.T) map[string]keepAllProbeRun {
	t.Helper()
	documents := keepAllProbeDocuments(t)
	routeNames := append([]string(nil), Targets()...)
	sort.Strings(routeNames)
	runs := make(map[string]keepAllProbeRun, len(documents)*len(routeNames))
	for _, docName := range sortedStringKeys(documents) {
		for _, routeName := range routeNames {
			route, err := targetRouteFor(routeName)
			if err != nil {
				t.Fatalf("resolving %s route: %v", routeName, err)
			}
			target, err := keepAllProbeConvert(route, documents[docName])
			if err != nil {
				t.Fatalf("converting %s/%s: %v", routeName, docName, err)
			}
			rerun, err := keepAllProbeConvert(route, documents[docName])
			if err != nil {
				t.Fatalf("rerunning %s/%s: %v", routeName, docName, err)
			}
			runs[routeName+"/"+docName] = keepAllProbeRun{target: target, rerun: rerun}
		}
	}
	return runs
}

func keepAllProbeReceipts(t *testing.T) map[string]string {
	t.Helper()
	runs := keepAllProbeTargets(t)
	receipts := make(map[string]string, len(runs))
	for label, run := range runs {
		route, _, ok := strings.Cut(label, "/")
		if !ok {
			t.Fatalf("probe label %q missing route", label)
		}
		if routesAddedAfterTheBeforeArm[route] {
			continue
		}
		digest, err := keepAllCanonicalForm(route, run.target.Data, run.rerun.Data)
		if err != nil {
			t.Fatalf("canonicalising %s: %v", label, err)
		}
		receipts[label] = digest
	}
	return receipts
}

func TestKeepAllConversionsMatchTheBeforeArmReceipts(t *testing.T) {
	if len(keepAllBeforeArmReceipts) == 0 {
		t.Fatal("no before-arm receipts committed")
	}
	converted := keepAllProbeReceipts(t)
	for label, want := range converted {
		route, _, _ := strings.Cut(label, "/")
		if routesAddedAfterTheBeforeArm[route] {
			if _, recorded := keepAllBeforeArmReceipts[label]; recorded {
				t.Errorf("%s: unexpected before-arm receipt for newer route", label)
			}
			continue
		}
		recorded, ok := keepAllBeforeArmReceipts[label]
		if !ok {
			t.Errorf("%s: missing before-arm receipt", label)
			continue
		}
		if want != recorded {
			t.Errorf("%s: canonical sha256 %s != before-arm %s", label, want, recorded)
		}
	}
	for label := range keepAllBeforeArmReceipts {
		if _, ok := converted[label]; !ok {
			t.Errorf("%s: stale before-arm receipt", label)
		}
	}
}

func TestKeepAllSchemasCoverEveryMintedValueInTheProbe(t *testing.T) {
	schemas := keepAllSchemas()
	for label, run := range keepAllProbeTargets(t) {
		route, _, ok := strings.Cut(label, "/")
		if !ok {
			t.Fatalf("probe label %q missing route", label)
		}
		schema, known := schemas[route]
		if !known {
			t.Fatalf("%s: no schema declared", label)
		}
		values, err := keepAllTargetValues(route, run.target.Data)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		again, err := keepAllTargetValues(route, run.rerun.Data)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		var uncovered []string
		for i, value := range values {
			var mirror any
			if i < len(again) {
				mirror = again[i]
			}
			keepAllWalkParallel(value, mirror, nil, keepAllSchemaForRecord(schema, value),
				func(path []keepAllJSONStep, sc keepAllSchema, v, m any) {
					text, isStr := v.(string)
					if !isStr {
						return
					}
					if other, otherStr := m.(string); !otherStr || other != text {
						_, inDef := keepAllPatternMatching(path, sc.definitions)
						_, inRef := keepAllPatternMatching(path, sc.references)
						if !inDef && !inRef {
							uncovered = append(uncovered, keepAllPathString(path)+" ("+text+")")
						}
					}
				})
		}
		if len(uncovered) > 0 {
			sort.Strings(uncovered)
			t.Errorf("%s: %d uncovered differing path(s): %s", label, len(uncovered), strings.Join(uncovered, ", "))
		}
	}
}

func TestZZProbe0009b(t *testing.T) {
	if os.Getenv("CCC_0009B_PROBE") == "" {
		t.Skip("set CCC_0009B_PROBE=1 to print the keep-all receipts (docs/evidence/0009b-probe)")
	}
	runs := keepAllProbeTargets(t)
	for _, label := range sortedStringKeys(runs) {
		route, _, ok := strings.Cut(label, "/")
		if !ok {
			t.Fatalf("probe label %q missing route", label)
		}
		run := runs[label]
		digest, err := keepAllCanonicalForm(route, run.target.Data, run.rerun.Data)
		if err != nil {
			t.Fatalf("canonicalising %s: %v", label, err)
		}
		fmt.Printf("PROBE-CANON %s: sha256=%s bytes=%d\n", label, digest, len(run.target.Data))
		var rows []string
		for _, loss := range run.target.Losses {
			if loss.Count > 0 {
				rows = append(rows, fmt.Sprintf("%s=%d", loss.Category, loss.Count))
			}
		}
		sort.Strings(rows)
		fmt.Printf("PROBE-CARRIED %s: %+v\n", label, run.target.Carried)
		fmt.Printf("PROBE-LOSS %s: [%s]\n", label, strings.Join(rows, " "))
	}
}
