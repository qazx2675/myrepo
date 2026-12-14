import { describe, it, beforeEach } from "node:test";
import assert from "node:assert/strict";

import {
  DEFAULT_MAX_CHARS,
  DEFAULT_MAX_URL_BYTES,
  stripMaskTokensForSearch,
  sanitizeSearchOperators,
  summarizeAnswer,
  buildSearchQuery,
  buildGoogleSearchUrl,
} from "../lib/context.js";

import {
  DEFAULT_SETTINGS,
  _clearMemoryStorage,
  loadSettings,
  saveSettings,
  resetSettings,
  loadPinnedContexts,
  savePinnedContexts,
  loadChats,
  saveChat,
  deleteChat,
  createChatRecord,
  addTurnVersion,
} from "../lib/storage.js";

describe("context.js", () => {
  it("exports expected budget constants", () => {
    assert.equal(DEFAULT_MAX_CHARS, 1000);
    assert.equal(DEFAULT_MAX_URL_BYTES, 9000);
  });

  it("summarizeAnswer cleans code fences, tables, and extra whitespace", () => {
    const md = [
      "### 점검 결과",
      "",
      "| 서버 | 상태 |",
      "| --- | --- |",
      "| P_1 | 정상 |",
      "",
      "```bash",
      "systemctl status tomcat",
      "echo 'long debug output'",
      "```",
      "",
      "자세한 내용은   `zevu5_123`   로그를 확인하세요.",
    ].join("\n");

    const summary = summarizeAnswer(md, 200);
    assert.ok(!summary.includes("\n"));
    assert.ok(!summary.includes("```"));
    assert.ok(!summary.includes("|"));
    assert.ok(!summary.includes("systemctl status tomcat"));
    assert.ok(summary.includes("점검 결과"));
    assert.ok(summary.includes("zevu5_123"));
    assert.ok(summary.length <= 200);
  });

  it("buildSearchQuery handles empty pinned contexts and 1 turn", () => {
    const result = buildSearchQuery({
      pinnedContexts: [{ id: "p1", text: "비활성 맥락", enabled: false }],
      turns: [
        {
          questionMasked: "RHEL6에서 OpenSSL 버전 확인 방법은?",
          answerMarkdown: "`openssl version -a` 명령어로 확인할 수 있습니다.",
        },
      ],
      currentQuestion: "TLS 1.2 지원 여부도 같이 볼 수 있나요?",
    });

    assert.ok(!result.query.includes("[고정 맥락]"));
    assert.ok(result.query.includes("[이전 대화]"));
    assert.ok(result.query.includes("[Q] RHEL6에서 OpenSSL 버전 확인 방법은?"));
    assert.ok(result.query.includes("[A] openssl version -a 명령어로 확인할 수 있습니다."));
    assert.ok(result.query.includes("[현재 질문]\nTLS 1.2 지원 여부도 같이 볼 수 있나요?"));
    assert.equal(result.includedTurnCount, 1);
    assert.equal(result.truncated, false);
    assert.equal(result.charCount, result.query.length);
    assert.equal(result.encodedBytes, encodeURIComponent(result.query).length);
  });

  it("buildSearchQuery summarizes older turns as 1-line topics and keeps last 2 turns detailed for 4 turns", () => {
    const turns = [
      { question: "첫 번째 질문: Tomcat 포트 변경", answer: "server.xml 수정" },
      { question: "두 번째 질문: JVM 힙 메모리 설정", answer: "setenv.sh에 Xms/Xmx 지정" },
      { questionMasked: "세 번째 질문: GC 로그 활성화", answerMarkdown: "-Xloggc 옵션을 추가합니다." },
      { questionMasked: "네 번째 질문: Thread Dump 추출", answerMarkdown: "kill -3 PID 또는 jstack 사용" },
    ];

    const result = buildSearchQuery({
      pinnedContexts: [{ id: "1", text: "OS: RHEL 6.10", enabled: true }],
      turns,
      currentQuestion: "힙 덤프 자동 생성 옵션은?",
    });

    assert.ok(result.query.includes("[고정 맥락]\nOS: RHEL 6.10"));
    assert.ok(result.query.includes("[이전 주제] 첫 번째 질문: Tomcat 포트 변경"));
    assert.ok(result.query.includes("[이전 주제] 두 번째 질문: JVM 힙 메모리 설정"));
    assert.ok(!result.query.includes("server.xml 수정"));
    assert.ok(!result.query.includes("setenv.sh에 Xms/Xmx 지정"));
    assert.ok(result.query.includes("[Q] 세 번째 질문: GC 로그 활성화 / [A] -Xloggc 옵션을 추가합니다."));
    assert.ok(result.query.includes("[Q] 네 번째 질문: Thread Dump 추출 / [A] kill -3 PID 또는 jstack 사용"));
    assert.ok(result.query.includes("[현재 질문]\n힙 덤프 자동 생성 옵션은?"));
    assert.equal(result.includedTurnCount, 4);
    assert.equal(result.truncated, false);
  });

  it("buildSearchQuery enforces both maxChars and maxUrlBytes with long Korean text", () => {
    const longKorean = "한글테스트문장입니다".repeat(120); // 1080 chars -> 9720 encoded bytes
    const turns = [
      { questionMasked: "과거 주제 1 " + "가나다라마바사".repeat(15), answerMarkdown: "답변 1" },
      { questionMasked: "과거 주제 2 " + "아자차카타파하".repeat(15), answerMarkdown: "답변 2" },
      { questionMasked: "최근 질문 1 " + "사내서버점검".repeat(20), answerMarkdown: "최근 답변 1 " + "세부내용".repeat(50) },
      { questionMasked: "최근 질문 2 " + "보안패치확인".repeat(20), answerMarkdown: "최근 답변 2 " + "패치절차".repeat(50) },
    ];

    const result = buildSearchQuery({
      pinnedContexts: [{ id: "1", text: "고정환경: 폐쇄망 RHEL6", enabled: true }],
      turns,
      currentQuestion: longKorean,
    });

    assert.equal(result.truncated, true);
    assert.ok(result.charCount <= 1000, `charCount ${result.charCount} exceeded 1000`);
    assert.ok(result.encodedBytes <= 9000, `encodedBytes ${result.encodedBytes} exceeded 9000`);
    assert.equal(result.query.length, result.charCount);
    assert.equal(encodeURIComponent(result.query).length, result.encodedBytes);

    // Also verify tight URL byte budget triggers even when charCount < maxChars
    const byteTight = buildSearchQuery({
      pinnedContexts: [],
      turns,
      currentQuestion: "한글질문".repeat(150),
      maxChars: 1000,
      maxUrlBytes: 1800,
    });
    assert.equal(byteTight.truncated, true);
    assert.ok(byteTight.charCount <= 1000);
    assert.ok(byteTight.encodedBytes <= 1800);
  });

  it("buildGoogleSearchUrl uses standard Google Search URL without udm=50", () => {
    const url = buildGoogleSearchUrl("테스트 쿼리 & 옵션");
    assert.equal(
      url,
      "https://www.google.com/search?q=" + encodeURIComponent("테스트 쿼리 & 옵션")
    );
    assert.ok(!url.includes("udm=50"));
  });

  it("stripMaskTokensForSearch and buildSearchQuery remove *** without affecting search", () => {
    assert.equal(
      stripMaskTokensForSearch("RHEL에서 *** (***) 권한 오류 해결 방법"),
      "RHEL에서 권한 오류 해결 방법"
    );
    assert.equal(
      stripMaskTokensForSearch("ssh ***@*** 접속 타임아웃 해결 방법"),
      "ssh 접속 타임아웃 해결 방법"
    );
    assert.equal(stripMaskTokensForSearch("***"), "");

    const built = buildSearchQuery({
      pinnedContexts: [{ id: "p1", text: "서버 *** 환경", enabled: true }],
      turns: [
        {
          questionMasked: "호스트 *** 의 *** 경로 오류",
          answerMarkdown: "*** 설정과 `chmod` 확인",
        },
      ],
      currentQuestion: "서버 *** ( *** ) 에서 nginx 502 해결 방법",
    });

    assert.ok(!built.query.includes("***"));
    assert.ok(!built.query.includes("*"));
    assert.ok(built.query.includes("서버 환경"));
    assert.ok(built.query.includes("서버 에서 nginx 502 해결 방법"));

    const url = buildGoogleSearchUrl(built.query);
    assert.ok(!url.includes("%2A"));
    assert.ok(!url.includes("*"));
  });

  it("sanitizes pipe and shell operators and line breaks for Google Search URLs", () => {
    const q =
      "rpm -qa|grep container 헀을때 도커와 관련된 패키지 때문에 레드햇에서 um update 의존성으로 업데이트를 못하는 상태이다.";
    assert.equal(
      sanitizeSearchOperators("cmd1|cmd2 || cmd3 && cmd4; `id` $(uname) <in >out\nline2"),
      "cmd1 cmd2 cmd3 cmd4 id uname) in out line2"
    );

    const built = buildSearchQuery({
      pinnedContexts: [],
      turns: [],
      currentQuestion: q,
    });

    assert.ok(!built.query.includes("|"));
    assert.ok(!built.query.includes("[현재 질문]"));
    assert.ok(built.query.includes("rpm -qa grep container"));

    const url = buildGoogleSearchUrl(built.query + "\n추가 줄; `cat` && <tag>");
    assert.ok(!url.includes("%7C"));
    assert.ok(!url.includes("%3B"));
    assert.ok(!url.includes("%60"));
    assert.ok(!url.includes("%3C"));
    assert.ok(!url.includes("%3E"));
    assert.ok(!url.includes("%26%26"));
    assert.ok(!url.includes("%24%28"));
    assert.ok(!url.includes("%0A"));
    assert.ok(!url.includes("%0D"));
  });

  it("excludes failed (error/loading) turns from conversation context so follow-up queries succeed without /clear", () => {
    const turns = [
      {
        id: "t-err",
        questionMasked: "rpm -qa|grep container 실패 질문",
        activeVersionIndex: 0,
        versions: [
          {
            id: "v1",
            status: "error",
            answerMarkdown: "",
            error: "차단됨",
          },
        ],
      },
      {
        id: "t-load",
        questionMasked: "로딩 중인 질문",
        activeVersionIndex: 0,
        versions: [
          {
            id: "v2",
            status: "loading",
            answerMarkdown: "",
          },
        ],
      },
      {
        id: "t-ok",
        questionMasked: "RHEL8 yum 캐시 정리 방법은?",
        activeVersionIndex: 0,
        versions: [
          {
            id: "v3",
            status: "done",
            answerMarkdown: "`yum clean all` 명령어를 실행합니다.",
          },
        ],
      },
    ];

    const built = buildSearchQuery({
      pinnedContexts: [],
      turns,
      currentQuestion: "dnf도 동일하나요?",
    });

    assert.equal(built.includedTurnCount, 1);
    assert.ok(!built.query.includes("실패 질문"));
    assert.ok(!built.query.includes("로딩 중인 질문"));
    assert.ok(built.query.includes("RHEL8 yum 캐시 정리 방법은?"));
    assert.ok(built.query.includes("dnf도 동일하나요?"));

    const onlyErrors = buildSearchQuery({
      pinnedContexts: [],
      turns: [turns[0]],
      currentQuestion: "새로운 정상 질문",
    });
    assert.equal(onlyErrors.includedTurnCount, 0);
    assert.equal(onlyErrors.query, "새로운 정상 질문");
  });
});

describe("storage.js (in-memory Node fallback)", () => {
  beforeEach(() => {
    _clearMemoryStorage();
  });

  it("returns empty array for pinnedContexts by default and roundtrips updates", async () => {
    const initial = await loadPinnedContexts();
    assert.deepEqual(initial, []);

    await savePinnedContexts([
      { id: "pin-1", label: "환경", text: "RHEL 6.10", enabled: true },
    ]);
    const loaded = await loadPinnedContexts();
    assert.equal(loaded.length, 1);
    assert.equal(loaded[0].text, "RHEL 6.10");
    assert.equal(loaded[0].enabled, true);
  });

  it("deep-merges partial settings with DEFAULT_SETTINGS and supports resetSettings", async () => {
    const defaults = await loadSettings();
    assert.deepEqual(defaults, DEFAULT_SETTINGS);

    await saveSettings({
      masking: {
        enabled: { fqdn: false },
        extraDomains: ["corp.internal"],
      },
      ui: {
        sidebarOpen: true,
        bounds: { width: 520 },
      },
    });

    const merged = await loadSettings();
    assert.equal(merged.masking.enabled.fqdn, false);
    assert.equal(merged.masking.enabled.ipv4, true);
    assert.deepEqual(merged.masking.extraDomains, ["corp.internal"]);
    assert.deepEqual(merged.masking.prefixes, DEFAULT_SETTINGS.masking.prefixes);
    assert.equal(merged.ui.sidebarOpen, true);
    assert.equal(merged.ui.bounds.width, 520);
    assert.equal(merged.ui.bounds.height, 760);
    assert.equal(merged.ui.shortcuts.hide, "Escape");

    const reset = await resetSettings();
    assert.deepEqual(reset, DEFAULT_SETTINGS);
    const afterReset = await loadSettings();
    assert.deepEqual(afterReset, DEFAULT_SETTINGS);
  });

  it("roundtrips chats, addTurnVersion, deleteChat, and strips unmasked fields", async () => {
    const chat = createChatRecord("테스트 대화");
    assert.ok(chat.id.startsWith("chat-"));
    assert.deepEqual(chat.turns, []);

    const turnId = "turn-1";
    chat.turns.push({
      id: turnId,
      questionMasked: "서버 [HOST_1] 점검 방법",
      rawQuestion: "서버 web101 점검 방법",
      unmaskedText: "secret",
      activeVersionIndex: 0,
      versions: [
        {
          id: "v1",
          answerMarkdown: "첫 번째 답변",
          rawAnswer: "unmasked secret",
          sourceUrl: "https://www.google.com/search?q=test",
        },
      ],
    });

    addTurnVersion(chat, turnId, {
      id: "v2",
      answerMarkdown: "재실행 두 번째 답변",
      rawQuestion: "should be stripped",
    });

    assert.equal(chat.turns[0].versions.length, 2);
    assert.equal(chat.turns[0].activeVersionIndex, 1);

    await saveChat(chat);
    const loadedChats = await loadChats();
    assert.equal(loadedChats.length, 1);

    const savedTurn = loadedChats[0].turns[0];
    assert.equal(savedTurn.questionMasked, "서버 [HOST_1] 점검 방법");
    assert.equal(savedTurn.rawQuestion, undefined);
    assert.equal(savedTurn.unmaskedText, undefined);
    assert.equal(savedTurn.versions.length, 2);
    assert.equal(savedTurn.activeVersionIndex, 1);
    assert.equal(savedTurn.versions[0].rawAnswer, undefined);
    assert.equal(savedTurn.versions[1].rawQuestion, undefined);
    assert.equal(savedTurn.versions[1].answerMarkdown, "재실행 두 번째 답변");

    const deleted = await deleteChat(chat.id);
    assert.equal(deleted, true);
    assert.deepEqual(await loadChats(), []);
  });
});
