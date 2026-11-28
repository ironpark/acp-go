package tsdef

import (
	"slices"
	"strings"
	"testing"
)

func TestZodWrappersAndLiterals(t *testing.T) {
	schemas, err := ParseZod("zod.ts", []byte(`
 import * as z from "zod/v4";
 export const zText = z.string();
 export const zValue = z.object({
  label: zText.optional().default("value"),
  data: defaultOnError(z.record(z.string(),z.unknown()).nullish(),()=>undefined),
  entries: requiredDefaultOnError(vecSkipError(z.number().int()),()=>[]),
  options: defaultOnError(z.object({ enabled: z.boolean() }),()=>({enabled:false})),
  currency: z.string().regex(/^[A-Z]{3}$/),
  time: z.iso.datetime({offset:true}),
 });
 `))
	if err != nil {
		t.Fatal(err)
	}
	fields := schemas["zValue"].Fields
	label := fields[0].Schema
	if label.Kind != "default" || label.Inner.Kind != "optional" || label.Inner.Inner.Ref != "zText" || string(label.Value) != `"value"` {
		t.Fatalf("lost wrapper order: %+v", label)
	}
	if fields[1].Schema.Value != nil {
		t.Fatal("undefined fallback was converted to null")
	}
	if fields[2].Schema.Kind != "requiredCatch" || fields[2].Schema.Inner.Kind != "skipArray" {
		t.Fatal("lost required recovery")
	}
	if string(fields[3].Schema.Value) != `{"enabled":false}` {
		t.Fatal("lost literal object fallback")
	}
	if fields[4].Schema.Pattern != "^[A-Z]{3}$" || !fields[5].Schema.Offset {
		t.Fatal("lost string constraints")
	}
}
func TestZodLooseObject(t *testing.T) {
	schemas, err := ParseZod("zod.ts", []byte(`export const zError = z.looseObject({ code: z.int(), data: z.unknown().optional() });`))
	if err != nil {
		t.Fatal(err)
	}
	if z := schemas["zError"]; z.Kind != "object" || !z.Loose || len(z.Fields) != 2 {
		t.Fatalf("looseObject parsed as %+v", z)
	}
}

func TestUnsupportedZodFails(t *testing.T) {
	for _, source := range []string{
		`export const zX = z.string().transform(v=>v);`,
		`export const zX = z.string().regex(/foo/i);`,
		`export const zX = z.string().default(makeValue());`,
		`export const zX = z.object({...other});`,
		`export const zX = z.iso.datetime({local:true});`,
		`export const zX = z.number().gte("zero");`,
		`export const zX = custom(z.string());`,
		`export const zX = z.literal(["a","b"]);`,
	} {
		_, err := ParseZod("zod.ts", []byte(source))
		if err == nil || !strings.Contains(err.Error(), "zod.ts:1:") {
			t.Fatalf("expected source-located error for %s; got %v", source, err)
		}
	}
	if _, err := ParseZod("zod.ts", []byte(`export const zX = zMissing.optional();`)); err == nil {
		t.Fatal("accepted unresolved reference")
	}
}

func TestZodOptionalStringTag(t *testing.T) {
	schemas, err := ParseZod("zod.ts", []byte(`export const zIdle = defaultOnErrorOptionalStringTag(z.object({ reason: z.string().optional() }), "reason");`))
	if err != nil {
		t.Fatal(err)
	}
	if z := schemas["zIdle"]; z.Kind != "dropMalformedTag" || z.Tag != "reason" || z.Inner.Kind != "object" {
		t.Fatalf("got %+v", z)
	}
	if _, err := ParseZod("zod.ts", []byte(`export const zIdle = defaultOnErrorOptionalStringTag(z.object({}), 1);`)); err == nil {
		t.Fatal("accepted a non-string tag name")
	}
}

func TestZodKeyAndTagGuards(t *testing.T) {
	schemas, err := ParseZod("zod.ts", []byte(`
export const zScope = forbidKeys(z.object({ requestId: z.string() }), ["sessionId", "toolCallId"]);
export const zReserved = untaggedFallback(z.object({ value: z.string() }), "type", { reserved: ["boolean"] });
export const zAllowed = untaggedFallback(z.object({ command: z.string() }), "type", { allowed: ["stdio"] });
export const zRequest = requireCompanionKey(z.object({ sessionId: z.string().nullish(), toolCallId: z.string().nullish() }), "toolCallId", "sessionId");
`))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]Zod{
		"zScope":    {Kind: "forbidKeys", Tags: []string{"sessionId", "toolCallId"}},
		"zReserved": {Kind: "reservedTags", Tag: "type", Tags: []string{"boolean"}},
		"zAllowed":  {Kind: "allowedTags", Tag: "type", Tags: []string{"stdio"}},
		"zRequest":  {Kind: "companionKey", Tag: "toolCallId", Tags: []string{"sessionId"}},
	} {
		got := schemas[name]
		if got.Kind != want.Kind || got.Tag != want.Tag || !slices.Equal(got.Tags, want.Tags) || got.Inner == nil || got.Inner.Kind != "object" {
			t.Errorf("%s = %+v, want kind %s tag %q tags %v around an object", name, got, want.Kind, want.Tag, want.Tags)
		}
	}
	for _, source := range []string{
		`export const zA = forbidKeys(z.object({}), []);`,
		`export const zA = forbidKeys(z.object({}), "type");`,
		`export const zA = untaggedFallback(z.object({}), "type", { other: ["a"] });`,
		`export const zA = untaggedFallback(z.object({}), "type", { reserved: ["a"], allowed: ["b"] });`,
		`export const zA = untaggedFallback(z.object({}), 1, { reserved: ["a"] });`,
		`export const zA = requireCompanionKey(z.object({}), "a");`,
		`export const zA = requireCompanionKey(z.object({}), "a", 1);`,
	} {
		if _, err := ParseZod("zod.ts", []byte(source)); err == nil {
			t.Errorf("%s: parsed, want an error", source)
		}
	}
}
