import assert from "node:assert/strict";
import test from "node:test";
import {
  fixHint,
  isAnyChecking,
  normalizeAccountId,
  summarizeRegions,
} from "./aws-accounts.ts";

test("normalizeAccountId strips whitespace and dashes from valid 12-digit account IDs", () => {
  assert.equal(normalizeAccountId(" 1234-5678-9012 "), "123456789012");
  assert.equal(normalizeAccountId("123456789012"), "123456789012");
});

test("normalizeAccountId returns null for invalid account IDs", () => {
  assert.equal(normalizeAccountId("12345678901"), null);
  assert.equal(normalizeAccountId("1234567890123"), null);
  assert.equal(normalizeAccountId("12345678901a"), null);
  assert.equal(normalizeAccountId(""), null);
});

test("isAnyChecking returns true when any account has verdict 'checking'", () => {
  assert.equal(isAnyChecking([{ verdict: "ready" }, { verdict: "checking" }]), true);
  assert.equal(isAnyChecking([{ verdict: "ready" }, { verdict: "partial" }]), false);
  assert.equal(isAnyChecking([]), false);
});

test("summarizeRegions counts ok, enabled, scpBlocked, and failing regions", () => {
  assert.deepEqual(
    summarizeRegions([
      { status: "ok" },
      { status: "ok" },
      { status: "denied_by_scp" },
      { status: "error" },
    ]),
    { ok: 2, enabled: 4, scpBlocked: 1, failing: 1 },
  );
  assert.deepEqual(summarizeRegions([]), {
    ok: 0,
    enabled: 0,
    scpBlocked: 0,
    failing: 0,
  });
});

test("fixHint returns exact copy for known failure statuses and null for ok/unknown", () => {
  assert.equal(
    fixHint("missing"),
    "Redeploy the latest stack to add this permission.",
  );
  assert.equal(
    fixHint("not_deployed_or_untrusted"),
    "Deploy or redeploy the KumoLensReadOnly stack with this workspace's external ID.",
  );
  assert.equal(
    fixHint("denied_by_scp"),
    "Blocked by a service control policy — expected if intentional.",
  );
  assert.equal(
    fixHint("denied"),
    "The role cannot read this region. Redeploy the latest stack.",
  );
  assert.equal(
    fixHint("not_enrolled"),
    "Enable this service in the management account.",
  );
  assert.equal(
    fixHint("error"),
    "Unexpected AWS error. Recheck; contact support if it persists.",
  );
  assert.equal(fixHint("ok"), null);
  assert.equal(fixHint("unknown"), null);
});
