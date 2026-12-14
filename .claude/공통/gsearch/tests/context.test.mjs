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

  it("drops only the oldest turn when exceeding 1,000 chars, proceeds even if still over 1,000, and supports dropOldestCount=2 for retry", () => {
    const turns = [
      { questionMasked: "가장 오래된 첫 질문", answerMarkdown: "답변 1" },
      { questionMasked: "두 번째 오래된 질문", answerMarkdown: "답변 2" },
      {
        questionMasked: "세 번째 질문 " + "가나다라".repeat(30),
        answerMarkdown: "세 번째 답변 " + "마바사아".repeat(45),
      },
      {
        questionMasked: "네 번째 질문 " + "자차카타".repeat(30),
        answerMarkdown: "네 번째 답변 " + "파하가나".repeat(45),
      },
    ];

    // 1) Over 1,000 chars -> drops only 1 oldest turn and proceeds even though still > 1,000
    const longCurrent = "현재 질문입니다 ".repeat(60);
    const first = buildSearchQuery({
      pinnedContexts: [{ id: "1", text: "고정환경: RHEL8", enabled: true }],
      turns,
      currentQuestion: longCurrent,
    });

    assert.deepEqual(first.droppedQuestions, ["가장 오래된 첫 질문"]);
    assert.equal(first.includedTurnCount, 3);
    assert.equal(first.totalValidTurnCount, 4);
    assert.equal(first.truncated, true);
    assert.equal(first.exceededLimit, true);
    assert.ok(first.charCount > 1000);
    assert.ok(!first.query.includes("가장 오래된 첫 질문"));
    assert.ok(first.query.includes("두 번째 오래된 질문"));
    assert.ok(first.query.includes(longCurrent.trim()));

    // 2) Retry with dropOldestCount=2 -> drops 2 oldest turns total
    const retry = buildSearchQuery({
      pinnedContexts: [{ id: "1", text: "고정환경: RHEL8", enabled: true }],
      turns,
      currentQuestion: longCurrent,
      dropOldestCount: 2,
    });

    assert.deepEqual(retry.droppedQuestions, ["가장 오래된 첫 질문", "두 번째 오래된 질문"]);
    assert.equal(retry.includedTurnCount, 2);
    assert.equal(retry.totalValidTurnCount, 4);
    assert.equal(retry.truncated, true);
    assert.ok(!retry.query.includes("가장 오래된 첫 질문"));
    assert.ok(!retry.query.includes("두 번째 오래된 질문"));
    assert.ok(retry.query.includes("세 번째 질문"));
    assert.ok(retry.query.includes("네 번째 질문"));

    // 3) Over 1,000 chars initially, but dropping 1 oldest turn brings it <= 1,000
    const borderline = buildSearchQuery({
      pinnedContexts: [],
      turns: [
        { questionMasked: "첫 질문 " + "가".repeat(40), answerMarkdown: "답변" },
        { questionMasked: "둘째 질문", answerMarkdown: "답변" },
        { questionMasked: "셋째 질문", answerMarkdown: "답변" },
      ],
      currentQuestion: "나".repeat(940),
    });
    assert.deepEqual(borderline.droppedQuestions, ["첫 질문 " + "가".repeat(40)]);
    assert.equal(borderline.exceededLimit, false);
    assert.ok(borderline.charCount <= 1000);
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
      droppedQuestions: ["오래된 질문 1", "오래된 질문 2"],
      droppedNotice: '1,000자 초과 검색 실패로 이전 질문 2건 제외 후 재시도됨: "오래된 질문 1", "오래된 질문 2"',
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
    assert.deepEqual(savedTurn.versions[1].droppedQuestions, ["오래된 질문 1", "오래된 질문 2"]);
    assert.ok(savedTurn.versions[1].droppedNotice.includes("오래된 질문 1"));

    const deleted = await deleteChat(chat.id);
    assert.equal(deleted, true);
    assert.deepEqual(await loadChats(), []);
  });
});
