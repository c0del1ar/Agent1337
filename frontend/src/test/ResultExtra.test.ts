import { describe, it, expect } from "vitest";
import { extraFacts, groupByTarget, parseExtra } from "../lib/resultExtra";
import type { ResultRow } from "../lib/wails";

function row(partial: Partial<ResultRow>): ResultRow {
  return { seq: 1, target: "10.0.0.1", state: "open", ...partial };
}

describe("parseExtra", () => {
  it("returns null for absent, empty, and non-object payloads", () => {
    expect(parseExtra(undefined)).toBeNull();
    expect(parseExtra("")).toBeNull();
    expect(parseExtra("{}")).toBeNull();
    expect(parseExtra("[1,2]")).toBeNull();
    expect(parseExtra("null")).toBeNull();
  });

  it("returns null instead of throwing on malformed JSON", () => {
    expect(parseExtra("{not json")).toBeNull();
    expect(parseExtra('{"a":')).toBeNull();
  });

  it("parses an object payload", () => {
    expect(parseExtra('{"service":"ssh"}')).toEqual({ service: "ssh" });
  });
});

describe("extraFacts", () => {
  it("orders facts by reader priority, not by key order in the JSON", () => {
    const facts = extraFacts({ service: "ssh", severity: "high", cvss: 9.8 });
    expect(facts.map((f) => f.label)).toEqual(["Severity", "CVSS score", "Service"]);
  });

  it("tones severity and exploit flags", () => {
    const [high] = extraFacts({ severity: "HIGH" });
    expect(high.tone).toBe("error");

    const [medium] = extraFacts({ severity: "medium" });
    expect(medium.tone).toBe("warn");

    const [kev] = extraFacts({ kev: true });
    expect(kev).toMatchObject({ value: "yes", tone: "error" });

    const [ransom] = extraFacts({ ransomware: "Known" });
    expect(ransom.tone).toBe("error");
  });

  it("does not tone a false KEV flag", () => {
    const [kev] = extraFacts({ kev: false });
    expect(kev).toMatchObject({ value: "no" });
    expect(kev.tone).toBeUndefined();
  });

  it("joins arrays and drops empty or nested values", () => {
    const facts = extraFacts({ tech: ["nginx", "php"], security_headers: [], nested: { a: 1 } });
    expect(facts).toEqual([{ label: "Tech", value: "nginx, php", tone: undefined }]);
  });

  it("keeps numeric zero and skips blank strings", () => {
    expect(extraFacts({ status: 0 }).map((f) => f.value)).toEqual(["0"]);
    expect(extraFacts({ title: "   " })).toEqual([]);
  });

  it("returns nothing for an object with only unknown keys", () => {
    expect(extraFacts({ some_future_field: "x" })).toEqual([]);
  });
});

describe("groupByTarget", () => {
  it("keeps first-appearance order rather than sorting hosts", () => {
    const groups = groupByTarget([
      row({ seq: 1, target: "b.example" }),
      row({ seq: 2, target: "a.example" }),
      row({ seq: 3, target: "b.example" }),
    ]);
    expect(groups.map((g) => g.target)).toEqual(["b.example", "a.example"]);
    expect(groups[0].rows.map((r) => r.seq)).toEqual([1, 3]);
  });

  it("handles an empty result set", () => {
    expect(groupByTarget([])).toEqual([]);
  });
});
