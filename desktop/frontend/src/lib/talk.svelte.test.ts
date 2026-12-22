import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";

const svc = vi.hoisted(() => ({
  State: vi.fn(),
  Stop: vi.fn(),
  Say: vi.fn(),
  Choose: vi.fn(),
  QueueRelease: vi.fn(),
  Feed: vi.fn(),
  FeedOutput: vi.fn(),
  Ended: vi.fn(),
  Setting: vi.fn(),
}));
vi.mock("@bindings/desktop", () => ({ TalkService: svc }));

const { setPushSource } = await import("./pushsource");
const { talk, TALK_POLL_MS, isTalkUnsupported, unsupportedState } = await import("./talk.svelte");

let n = 0;
let id = "";
const answer = { session: "x", caps: { feed: true, send: true, stop: true, cards: true }, composer: "resting", feedSeq: 7, health: "ok" };
const flush = async () => {
  for (let i = 0; i < 5; i++) await Promise.resolve();
};

beforeEach(() => {
  n++;
  id = `t${n}`;
  for (const f of Object.values(svc)) f.mockReset();
  svc.State.mockResolvedValue(answer);
  vi.useFakeTimers();
  vi.spyOn(document, "hasFocus").mockReturnValue(true);
});

afterEach(() => {
  setPushSource(null);
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("state", () => {
  it("is null before the first answer, and reading it writes nothing", () => {
    expect(talk.state(id)).toBeNull();
    expect(talk.unsupported(id)).toBe(false);
    expect(svc.State).not.toHaveBeenCalled();
  });

  it("holds the daemon's answer, feedSeq included", async () => {
    await talk.refresh(id);
    expect(svc.State).toHaveBeenCalledWith({ session: id });
    expect(talk.state(id)?.feedSeq).toBe(7);
    expect(talk.error(id)).toBe("");
  });

  it("does not share one session's answer with another", async () => {
    await talk.refresh(id);
    expect(talk.state(`${id}-other`)).toBeNull();
  });
});

describe("a daemon without these commands", () => {
  it.each(['unknown cmd "talkState"', "not yet"])("reads %s as unsupported, with every capability off", async (msg) => {
    svc.State.mockRejectedValue(new Error(msg));
    await talk.refresh(id);
    expect(talk.unsupported(id)).toBe(true);
    expect(talk.error(id)).toBe("");
    const s = talk.state(id);
    expect(s?.health).toBe("unsupported");
    expect(s?.caps).toEqual({ feed: false, send: false, stop: false, cards: false });
  });

  it("recovers when a restarted daemon answers", async () => {
    svc.State.mockRejectedValueOnce(new Error('unknown cmd "talkState"'));
    await talk.refresh(id);
    expect(talk.unsupported(id)).toBe(true);
    await talk.refresh(id);
    expect(talk.unsupported(id)).toBe(false);
    expect(talk.state(id)?.health).toBe("ok");
  });

  it("does not read a sentence that merely mentions the words as unsupported", () => {
    expect(isTalkUnsupported(new Error("the agent has not yet started"))).toBe(false);
    expect(isTalkUnsupported(new Error("dial unix: connection refused"))).toBe(false);
    expect(unsupportedState("s").session).toBe("s");
  });
});

describe("a daemon that is down", () => {
  it("keeps the last answer and says why", async () => {
    await talk.refresh(id);
    svc.State.mockRejectedValue(new Error("connection refused"));
    await talk.refresh(id);
    expect(talk.state(id)?.composer).toBe("resting");
    expect(talk.unsupported(id)).toBe(false);
    expect(talk.error(id)).toBe("connection refused");
  });
});

describe("the poller", () => {
  it("asks at once and then once a second", async () => {
    const end = talk.poll(id);
    await flush();
    expect(svc.State).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS * 3);
    expect(svc.State).toHaveBeenCalledTimes(4);
    expect(TALK_POLL_MS).toBe(1000);
    end();
  });

  it("stops when it is ended", async () => {
    const end = talk.poll(id);
    await flush();
    end();
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS * 5);
    expect(svc.State).toHaveBeenCalledTimes(1);
  });

  it("asks nothing while the window has no focus, and resumes", async () => {
    const end = talk.poll(id);
    await flush();
    vi.mocked(document.hasFocus).mockReturnValue(false);
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS * 5);
    expect(svc.State).toHaveBeenCalledTimes(1);
    vi.mocked(document.hasFocus).mockReturnValue(true);
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS);
    expect(svc.State).toHaveBeenCalledTimes(2);
    end();
  });

  it("never has two asks out: a slow daemon is not piled onto", async () => {
    let release = (_: unknown) => {};
    svc.State.mockReturnValue(new Promise((r) => (release = r)));
    const end = talk.poll(id);
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS * 5);
    expect(svc.State).toHaveBeenCalledTimes(1);
    release(answer);
    await flush();
    end();
  });

  it("is shared by two views of one session and ends with the last", async () => {
    const a = talk.poll(id);
    const b = talk.poll(id);
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS);
    expect(svc.State).toHaveBeenCalledTimes(2);
    a();
    a(); // ending twice must not end the other view's poll
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS);
    expect(svc.State).toHaveBeenCalledTimes(3);
    b();
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS * 3);
    expect(svc.State).toHaveBeenCalledTimes(3);
  });
});

describe("the wrappers", () => {
  it("name the session they were asked about", async () => {
    svc.Stop.mockResolvedValue({ stopped: true });
    await expect(talk.stop(id)).resolves.toEqual({ stopped: true });
    expect(svc.Stop).toHaveBeenCalledWith({ session: id });

    await talk.choose(id, "h", "1");
    expect(svc.Choose).toHaveBeenCalledWith({ session: id, hash: "h", key: "1" });

    await talk.queueRelease(id);
    expect(svc.QueueRelease).toHaveBeenCalledWith({ session: id });

    await talk.say({ session: id, text: "hi" } as never);
    expect(svc.Say).toHaveBeenCalledWith({ session: id, text: "hi" });

    await talk.feed({ session: id } as never);
    expect(svc.Feed).toHaveBeenCalledWith({ session: id });

    await talk.feedOutput(id, "i1");
    expect(svc.FeedOutput).toHaveBeenCalledWith({ session: id, item: "i1" });

    svc.Ended.mockResolvedValue({ sessions: [{ id: "gone", reason: "PR #1 merged" }] });
    await talk.loadEnded();
    expect(talk.ended("gone")?.reason).toBe("PR #1 merged");
    expect(talk.endedList()).toHaveLength(1);
  });

  it("lets a refusal reach the caller, who shows it", async () => {
    svc.Stop.mockRejectedValue(new Error("A goal runs this session"));
    await expect(talk.stop(id)).rejects.toThrow("A goal runs this session");
  });

  it("rejects a stop the daemon refused as data, with its sentence", async () => {
    svc.Stop.mockResolvedValue({ stopped: false, why: "Could not reach the terminal" });
    await expect(talk.stop(id)).rejects.toBe("Could not reach the terminal");
  });
});

describe("a pushed source", () => {
  type Err = import("./pushsource").PushError;
  function source() {
    const h: { on?: (d: unknown) => void; onError?: (e: Err) => void; stop: ReturnType<typeof vi.fn> } = { stop: vi.fn() };
    const talkFn = vi.fn((_s: string, on: (d: unknown) => void, onError: (e: Err) => void) => {
      h.on = on;
      h.onError = onError;
      return h.stop;
    });
    setPushSource({ talk: talkFn, feed: vi.fn(), timeline: vi.fn(), diff: vi.fn() } as never);
    return h;
  }

  it("asks the daemon nothing and applies what is pushed", async () => {
    const h = source();
    const end = talk.poll(id);
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS * 3);
    expect(svc.State).not.toHaveBeenCalled();
    h.on!({ ...answer, session: id, feedSeq: 9 });
    expect(talk.state(id)?.feedSeq).toBe(9);
    expect(talk.answerCount(id)).toBe(1);
    end();
    expect(h.stop).toHaveBeenCalledOnce();
  });

  it("makes no State call after a choice", async () => {
    const h = source();
    talk.poll(id);
    svc.Choose.mockResolvedValue({ sent: true });
    await talk.choose(id, "h", "1");
    await flush();
    expect(svc.State).not.toHaveBeenCalled();
    expect(h.stop).not.toHaveBeenCalled();
  });

  it("makes no State call after a setting", async () => {
    source();
    talk.poll(id);
    svc.Setting.mockResolvedValue({ sent: true });
    await talk.setting({ session: id, agent: "claude", setting: "model", value: "opus" } as never);
    await flush();
    expect(svc.State).not.toHaveBeenCalled();
  });

  it("falls back to the interval when the topic is refused", async () => {
    const h = source();
    const end = talk.poll(id);
    h.onError!("limit");
    // The refused subscription is released at once, and only once.
    expect(h.stop).toHaveBeenCalledOnce();
    await vi.advanceTimersByTimeAsync(0);
    expect(svc.State).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS);
    expect(svc.State).toHaveBeenCalledTimes(2);
    // A press now refreshes again, as on the desktop.
    svc.Choose.mockResolvedValue({ sent: true });
    await talk.choose(id, "h", "1");
    expect(svc.State).toHaveBeenCalledTimes(3);
    end();
    expect(h.stop).toHaveBeenCalledOnce();
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS * 2);
    expect(svc.State).toHaveBeenCalledTimes(3);
  });

  it("polls, and refreshes after a press, when the source refuses before it returns", async () => {
    const stop = vi.fn();
    const talkFn = vi.fn((_s: string, _on: unknown, onError: (e: Err) => void) => {
      onError("unavailable");
      return stop;
    });
    setPushSource({ talk: talkFn, feed: vi.fn(), timeline: vi.fn(), diff: vi.fn() } as never);
    const end = talk.poll(id);
    await vi.advanceTimersByTimeAsync(0);
    expect(svc.State).toHaveBeenCalledTimes(1);
    expect(stop).toHaveBeenCalledOnce();
    svc.Choose.mockResolvedValue({ sent: true });
    await talk.choose(id, "h", "1");
    expect(svc.State).toHaveBeenCalledTimes(2);
    end();
  });

  it("starts no interval for a refusal that arrives after the last view ended", async () => {
    const h = source();
    const end = talk.poll(id);
    end();
    h.onError!("limit");
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS * 3);
    expect(svc.State).not.toHaveBeenCalled();
  });

  it("marks an unknown session unsupported and polls nothing", async () => {
    const h = source();
    talk.poll(id);
    h.onError!("unknown_session");
    await vi.advanceTimersByTimeAsync(TALK_POLL_MS * 2);
    expect(talk.unsupported(id)).toBe(true);
    expect(svc.State).not.toHaveBeenCalled();
  });
});

// A phone reaches store.svelte.ts through a vite alias. Its shim answers
// TalkService.Ended; the rest of the Conversation belongs to talk.svelte.ts.
describe("phone safety", () => {
  it("store.svelte.ts reads ended sessions only and does not import this file", async () => {
    const src = (await import("./store.svelte.ts?raw")).default;
    expect(src).not.toMatch(/import[^;]*(SSHService|talk\.svelte|ssh\.svelte)/);
    expect(new Set(src.match(/TalkService\.\w+/g))).toEqual(new Set(["TalkService.Ended"]));
  });
});
