import assert from "node:assert/strict";
import test from "node:test";
import { isAnyChecking, normalizeAccountId } from "./aws-accounts.ts";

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
