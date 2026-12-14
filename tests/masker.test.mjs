import { describe, it } from "node:test";
import assert from "node:assert/strict";
import {
  DEFAULT_MASK_SETTINGS,
  maskText,
  validateRegexPattern
} from "../lib/masker.js";

describe("masker", () => {
  it("masks /user paths completely and stops cleanly before @", () => {
    const res1 = maskText("check /user/asdf/tmp/test and /user01 and /user");
    assert.equal(res1.maskedText, "check *** and *** and ***");
    assert.equal(res1.detections.length, 3);
    assert.equal(res1.detections[0].type, "userPath");
    assert.equal(res1.detections[0].original, "/user/asdf/tmp/test");

    const res2 = maskText('ssh /user/asdf/tmp/test@s2asdf1111 "/user/a/b"');
    assert.equal(res2.maskedText, 'ssh ***@*** "***"');
  });

  it("masks IPv4 and IPv6 addresses", () => {
    const res = maskText(
      "v4=10.20.30.40 v6=fe80::1 full=2001:db8::8a2e:370:7334 loop=::1 nonip=999.1.1.1 time=12:34:56"
    );
    assert.equal(
      res.maskedText,
      "v4=*** v6=*** full=*** loop=*** nonip=999.1.1.1 time=12:34:56"
    );
    assert.deepEqual(
      res.detections.map((d) => [d.type, d.original]),
      [
        ["ipv4", "10.20.30.40"],
        ["ipv6", "fe80::1"],
        ["ipv6", "2001:db8::8a2e:370:7334"],
        ["ipv6", "::1"]
      ]
    );
  });

  it("masks all 3 MAC address formats", () => {
    const res = maskText(
      "macs: aa:bb:cc:dd:ee:ff, AA-BB-CC-DD-EE-FF, aabb.ccdd.eeff"
    );
    assert.equal(res.maskedText, "macs: ***, ***, ***");
    assert.equal(res.detections.length, 3);
    assert.ok(res.detections.every((d) => d.type === "mac"));
  });

  it("masks hostname templates T1/T2/T3, default custom rules, and newly added custom rules", () => {
    const res = maskText(
      "hosts: web1234 WEB1234ev01 s2asdf1111 zevu5_123 pk3host100"
    );
    assert.equal(res.maskedText, "hosts: *** *** *** *** ***");
    assert.deepEqual(
      res.detections.map((d) => [d.type, d.original]),
      [
        ["t1", "web1234"],
        ["t2", "WEB1234ev01"],
        ["t3", "s2asdf1111"],
        ["custom-zevu", "zevu5_123"],
        ["custom-pk3", "pk3host100"]
      ]
    );

    const customSettings = {
      ...DEFAULT_MASK_SETTINGS,
      customRules: [
        ...DEFAULT_MASK_SETTINGS.customRules,
        {
          id: "custom-ticket",
          name: "티켓번호",
          pattern: "\\bINC\\d{6}\\b",
          enabled: true
        }
      ]
    };
    const resCustom = maskText("see INC123456 on web1234", customSettings);
    assert.equal(resCustom.maskedText, "see *** on ***");
    assert.equal(resCustom.detections[0].type, "custom-ticket");
    assert.equal(resCustom.detections[0].label, "티켓번호");
  });

  it("masks FQDNs, extraDomains, and respects exclusions case-insensitively", () => {
    const settings = {
      ...DEFAULT_MASK_SETTINGS,
      extraDomains: ["mycorp.local"]
    };
    const res = maskText(
      "web1234.corp.internal app01.mycorp.local google.com RedHat.com web1234.example.com localhost",
      settings
    );
    assert.equal(
      res.maskedText,
      "*** *** google.com RedHat.com web1234.example.com localhost"
    );
    assert.deepEqual(
      res.detections.map((d) => [d.type, d.original]),
      [
        ["fqdn", "web1234.corp.internal"],
        ["extraDomain", "app01.mycorp.local"]
      ]
    );
  });

  it("supports per-detection override via disabledKeys", () => {
    const input = "ping 10.20.30.40 from web1234";
    const first = maskText(input);
    assert.equal(first.maskedText, "ping *** from ***");
    assert.equal(first.detections.length, 2);

    const ipKey = first.detections[0].key;
    const second = maskText(input, DEFAULT_MASK_SETTINGS, [ipKey]);
    assert.equal(second.maskedText, "ping 10.20.30.40 from ***");
    assert.equal(second.detections[0].enabled, false);
    assert.equal(second.detections[1].enabled, true);

    const third = maskText(input, DEFAULT_MASK_SETTINGS, new Set([ipKey]));
    assert.equal(third.maskedText, "ping 10.20.30.40 from ***");
    assert.equal(
      third.segments.map((s) => s.text).join(""),
      third.maskedText
    );
  });

  it("handles invalid custom regex and empty prefixes gracefully without throwing", () => {
    assert.deepEqual(validateRegexPattern("\\b(P)\\d+\\b"), { valid: true });
    const bad = validateRegexPattern("[unclosed");
    assert.equal(bad.valid, false);
    assert.ok(bad.error);

    const settings = {
      ...DEFAULT_MASK_SETTINGS,
      prefixes: [],
      customRules: [
        ...DEFAULT_MASK_SETTINGS.customRules,
        { id: "bad", name: "깨진 정규식", pattern: "[unclosed(", enabled: true },
        { id: "empty-match", name: "빈 매치", pattern: "a*", enabled: true }
      ]
    };

    const res = maskText("web1234 10.0.0.1 zevu5_123", settings);
    assert.equal(res.maskedText, "web1234 *** zevu5_123");
  });

  it("masks T3 hostnames without optional digit such as pixy1231 when prefix 'p' and T3 are enabled", () => {
    const settings = {
      ...DEFAULT_MASK_SETTINGS,
      prefixes: ["p"],
      enabled: {
        ...DEFAULT_MASK_SETTINGS.enabled,
        t1: true,
        t2: true,
        t3: true
      }
    };

    const res = maskText("check pixy1231 p2asdf1111 python process", settings);
    assert.equal(res.maskedText, "check *** *** python process");
    assert.deepEqual(
      res.detections.map((d) => [d.type, d.original]),
      [
        ["t3", "pixy1231"],
        ["t3", "p2asdf1111"]
      ]
    );

    const existing = maskText("s2asdf1111", DEFAULT_MASK_SETTINGS);
    assert.equal(existing.maskedText, "***");
    assert.equal(existing.detections[0].type, "t3");
  });
});
