import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { setImmediate as flush } from "node:timers/promises";
import { runInNewContext } from "node:vm";
import ts from "typescript";

/** 用可控时间和系统替身运行真实 ArkTS 会话逻辑，不访问用户剪贴板或服务器。 */
function setup() {
  const path = new URL(
    "../harmony/entry/src/main/ets/services/SyncManager.ets",
    import.meta.url,
  );
  const code = ts.transpileModule(readFileSync(path, "utf8"), {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
    },
  }).outputText;
  const state = {
    allowed: true,
    cancelled: 0,
    captures: 0,
    continuousTaskAllowed: false,
    continuousTaskId: 77,
    continuousTaskNotificationId: 88,
    continuousTaskRequests: [],
    continuousTaskStarts: 0,
    continuousTaskStops: [],
    count: 0,
    deferContinuousTaskStart: false,
    failRead: false,
    failUpload: false,
    failWrite: false,
    now: 100000,
    quota: 180000,
    reads: 0,
    remote: null,
    text: "pre-existing",
    uploads: [],
    writes: 0,
  };
  const timers = new Map();
  let seq = 0;
  let change;
  let continuousTaskCancel;
  let continuousTaskSuspend;
  const board = {
    getChangeCount() {
      return state.count;
    },
    async getData() {
      state.captures++;
      if (state.failRead) throw Error("permission");
      return {
        getPrimaryText() {
          return state.text;
        },
      };
    },
    off() {
      change = null;
    },
    on(_, callback) {
      change = callback;
    },
    async setData(text) {
      state.writes++;
      if (state.failWrite) throw Error("busy");
      state.text = text;
      state.count++;
      change?.();
    },
  };
  class WebDavService {
    async fetchLiveText() {
      state.reads++;
      return state.remote;
    }
    getLastFetchCode() {
      return state.fetchCode ?? 404;
    }
    async uploadLiveText(text, time) {
      state.uploads.push({ text, time });
      return { success: !state.failUpload };
    }
    failureMessage() {
      return "unavailable";
    }
    cancel() {}
  }
  class ContinuousTaskRequest {
    constructor() {
      this.backgroundTaskModes = [];
      this.backgroundTaskSubmodes = [];
    }

    isModeSupported() {
      return state.continuousTaskAllowed;
    }
  }
  const mocks = {
    "./PreferenceManager": {
      PreferenceManager: {
        getInstance() {
          return {
            async init() {},
            async loadConfig() {
              return { endpoint: "https://test.invalid" };
            },
          };
        },
      },
    },
    "./SyncWidget": {
      updateSyncWidget(deadline) {
        state.deadline = deadline;
      },
    },
    "./WebDavService": { WebDavService },
    "@ohos.abilityAccessCtrl": {
      default: {
        createAtManager() {
          return {
            async requestPermissionsFromUser() {
              return { authResults: [state.allowed ? 0 : -1] };
            },
          };
        },
      },
    },
    "@ohos.app.ability.wantAgent": {
      default: {
        async getWantAgent() {
          return {};
        },
        OperationType: { START_ABILITY: 1 },
        WantAgentFlags: { UPDATE_PRESENT_FLAG: 1 },
      },
    },
    "@ohos.notificationManager": {
      default: {
        ContentType: { NOTIFICATION_CONTENT_SYSTEM_LIVE_VIEW: 5 },
        async publish() {},
        SlotType: { LIVE_VIEW: 4 },
      },
    },
    "@ohos.pasteboard": {
      default: {
        createData(_, text) {
          return text;
        },
        getSystemPasteboard() {
          return board;
        },
      },
    },
    "@ohos.resourceschedule.backgroundTaskManager": {
      default: {
        BackgroundTaskMode: { MODE_DATA_TRANSFER: 1 },
        BackgroundTaskSubmode: { SUBMODE_LIVE_VIEW_NOTIFICATION: 3 },
        ContinuousTaskRequest,
        cancelSuspendDelay() {
          state.cancelled++;
        },
        off(type) {
          if (type === "continuousTaskCancel") continuousTaskCancel = null;
          if (type === "continuousTaskSuspend") continuousTaskSuspend = null;
        },
        on(type, callback) {
          if (type === "continuousTaskCancel") continuousTaskCancel = callback;
          if (type === "continuousTaskSuspend")
            continuousTaskSuspend = callback;
        },
        requestSuspendDelay(_, cb) {
          state.shortRequests = (state.shortRequests ?? 0) + 1;
          state.expire = cb;
          return { actualDelayTime: state.quota, requestId: 42 };
        },
        async startBackgroundRunning(_, request) {
          state.continuousTaskStarts++;
          state.continuousTaskRequests.push(request);
          if (!state.continuousTaskAllowed)
            throw Error("continuous task denied");
          if (state.deferContinuousTaskStart) {
            return new Promise((resolve) => {
              state.resolveContinuousTaskStart = () => {
                resolve({
                  continuousTaskId: state.continuousTaskId,
                  notificationId: state.continuousTaskNotificationId,
                });
              };
            });
          }
          return {
            continuousTaskId: state.continuousTaskId,
            notificationId: state.continuousTaskNotificationId,
          };
        },
        async stopBackgroundRunning(_, id) {
          state.continuousTaskStops.push(id);
        },
      },
    },
  };
  const out = {};
  runInNewContext(code, {
    clearTimeout(id) {
      timers.delete(id);
    },
    Date: class extends Date {
      static now() {
        return state.now;
      }
    },
    exports: out,
    require(name) {
      return mocks[name];
    },
    setTimeout(fn, delay) {
      timers.set(++seq, { at: state.now + delay, fn });
      return seq;
    },
  });
  const manager = out.SyncManager.getInstance();
  return {
    cancelContinuousTask() {
      continuousTaskCancel?.({ id: state.continuousTaskId, reason: 1 });
    },
    async copy(text) {
      state.text = text;
      state.count++;
      change?.();
      await flush();
    },
    manager,
    async start() {
      await manager.init({});
      manager.setForeground(true);
      await manager.startSession();
      await flush();
    },
    state,
    async step(ms) {
      state.now += ms;
      for (const [id, task] of [...timers]) {
        if (timers.has(id) && task.at <= state.now) {
          timers.delete(id);
          task.fn();
          await flush();
        }
      }
    },
    suspendContinuousTask() {
      continuousTaskSuspend?.({ continuousTaskId: state.continuousTaskId });
    },
  };
}

test("explicit start, no echo, A/B/A and hard stop", async () => {
  const { manager, state, start, copy, step } = setup();
  state.remote = { device: "desktop", text: "  A\n", timestamp: 1 };
  assert.equal(state.reads, 0);
  await start();
  await manager.startSession();
  assert.equal(state.reads, 1);
  assert.equal(state.text, "  A\n");
  assert.equal(state.deadline, state.now + 180000);
  assert.equal(state.uploads.length, 0);
  manager.setForeground(false);
  await copy("A");
  await copy("B");
  await copy("A");
  assert.deepEqual(
    state.uploads.map((item) => {
      return item.text;
    }),
    ["A", "B", "A"],
  );
  await step(180000);
  await copy("later");
  assert.equal(state.uploads.length, 3);
  assert.equal(state.deadline, 0);
  assert.equal(state.cancelled, 1);
});

test("continuous data transfer keeps the full session without transient quota", async () => {
  const { manager, state, start, step } = setup();
  state.continuousTaskAllowed = true;
  state.quota = 0;
  await start();
  assert.equal(state.continuousTaskStarts, 1);
  assert.deepEqual(
    Array.from(state.continuousTaskRequests[0].backgroundTaskModes),
    [1],
  );
  assert.deepEqual(
    Array.from(state.continuousTaskRequests[0].backgroundTaskSubmodes),
    [3],
  );
  assert.equal(state.shortRequests ?? 0, 0);
  assert.equal(state.deadline, state.now + 180000);
  assert.equal(manager.canReturnToDesktop(), true);
  manager.setForeground(false);
  await step(150000);
  assert.equal(state.deadline, state.now + 30000);
  await step(30000);
  assert.equal(state.deadline, 0);
  assert.deepEqual(state.continuousTaskStops, [state.continuousTaskId]);
});

test("continuous task cancellation stops the session without restarting", async () => {
  const { manager, state, start, cancelContinuousTask } = setup();
  state.continuousTaskAllowed = true;
  await start();
  cancelContinuousTask();
  await flush();
  assert.equal(manager.isRunning(), false);
  assert.equal(state.deadline, 0);
  assert.deepEqual(state.continuousTaskStops, []);
  manager.setForeground(true);
  await flush();
  assert.equal(state.continuousTaskStarts, 1);
});

test("a late continuous task grant is released after the session stops", async () => {
  const { manager, state } = setup();
  state.continuousTaskAllowed = true;
  state.deferContinuousTaskStart = true;
  await manager.init({});
  manager.setForeground(true);
  const pending = manager.startSession();
  await flush();
  await flush();
  assert.equal(state.continuousTaskStarts, 1);
  await manager.stopSession();
  state.resolveContinuousTaskStart?.();
  await pending;
  await flush();
  assert.equal(state.deadline, 0);
  assert.deepEqual(state.continuousTaskStops, [state.continuousTaskId]);
});

test("retry a failed write and upload with the same timestamp", async () => {
  const { state, start, step, copy } = setup();
  state.remote = { device: "desktop", text: "desktop", timestamp: 10 };
  state.failWrite = true;
  await start();
  state.failWrite = false;
  await step(3000);
  assert.equal(state.writes, 2);
  assert.equal(state.text, "desktop");
  state.failUpload = true;
  await copy("phone");
  state.failUpload = false;
  await step(3000);
  assert.equal(state.uploads.length, 2);
  assert.deepEqual(state.uploads[0], state.uploads[1]);
});

test("a blocked background read is recovered on foreground without overwriting it", async () => {
  const { manager, state, start, step, copy } = setup();
  await start();
  manager.setForeground(false);
  state.failRead = true;
  await copy("phone");
  state.remote = { device: "desktop", text: "old", timestamp: 2 };
  await step(1500);
  assert.equal(state.text, "phone");
  assert.equal(state.captures, 1);
  assert.equal(state.uploads.length, 0);
  state.failRead = false;
  manager.setForeground(true);
  await flush();
  assert.equal(state.uploads[0].text, "phone");
});

test("stop and restart discard late responses and old expiry callbacks", async () => {
  const { manager, state, start } = setup();
  let resolve;
  state.remote = new Promise((done) => {
    resolve = done;
  });
  await start();
  const expire = state.expire;
  await manager.stopSession();
  state.remote = null;
  await manager.startSession();
  await flush();
  const secondDeadline = state.deadline;
  const secondExpire = state.expire;
  manager.setForeground(false);
  resolve({ device: "desktop", text: "old", timestamp: 3 });
  expire();
  await flush();
  assert.equal(state.writes, 0);
  assert.ok(manager.isRunning());
  manager.setForeground(true);
  secondExpire();
  await flush();
  assert.equal(manager.canReturnToDesktop(), false);
  assert.ok(manager.isRunning());
  assert.equal(state.deadline, secondDeadline);
  await manager.stopSession();
  assert.equal(state.deadline, 0);
});

test("permission denied never reads existing or new text during a shortened session", async () => {
  const { manager, state, start, copy, step } = setup();
  state.allowed = false;
  state.quota = 60000;
  await start();
  assert.equal(state.deadline, state.now + 180000);
  await copy("private");
  await step(1500);
  assert.equal(state.captures, 0);
  assert.equal(state.uploads.length, 0);
  manager.setForeground(false);
  assert.equal(state.deadline, state.now + 60000);
  await step(59999);
  assert.notEqual(state.deadline, 0);
  await step(1);
  assert.equal(state.deadline, 0);
});

test("missed system events sync once, without sending the pre-session text", async () => {
  const { manager, state, start, step } = setup();
  await start();
  manager.setForeground(false);
  await step(1500);
  assert.equal(state.captures, 0);
  state.text = "copied in another app";
  state.count++;
  await step(1500);
  await step(1500);
  manager.setForeground(true);
  await flush();
  assert.equal(state.captures, 1);
  assert.equal(state.uploads[0].text, state.text);
  assert.equal(state.uploads.length, 1);
});

test("without a background grant leaving the app ends the session", async () => {
  const { manager, state, start } = setup();
  state.quota = 0;
  await start();
  assert.equal(manager.canReturnToDesktop(), false);
  manager.setForeground(false);
  assert.equal(state.deadline, 0);
});

/** 运行真实的 Ability 生命周期，卡片启动会退回桌面，普通启动保留应用页面。 */
test("opening app and card routes share one deadline and require no send action", async () => {
  const { manager, state, step } = setup();
  const path = new URL(
    "../harmony/entry/src/main/ets/entryability/EntryAbility.ets",
    import.meta.url,
  );
  const code = ts.transpileModule(readFileSync(path, "utf8"), {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
    },
  }).outputText;
  const out = {};
  const mocks = {
    "../services/SyncManager": {
      SyncManager: {
        getInstance() {
          return manager;
        },
      },
    },
    "@ohos.app.ability.UIAbility": { default: class {} },
  };
  runInNewContext(code, {
    exports: out,
    require(name) {
      return mocks[name];
    },
  });
  const app = new out.default();
  let returns = 0;
  app.context = {
    async moveAbilityToBackground() {
      returns++;
      app.onBackground();
    },
  };
  app.onCreate({});
  app.onForeground();
  await app.onWindowStageCreate({ async loadContent() {} });
  await flush();
  const deadline = state.now + 180000;
  assert.equal(state.deadline, deadline);
  assert.equal(returns, 0);
  await step(5000);
  app.onBackground();
  app.onNewWant({
    parameters: { params: JSON.stringify({ action: "start_sync" }) },
  });
  app.onForeground();
  await flush();
  assert.equal(state.deadline, deadline);
  assert.equal(returns, 1);
  app.onNewWant({ parameters: { action: "stop_sync" } });
  app.onForeground();
  await flush();
  assert.equal(state.deadline, 0);
  app.onNewWant({ parameters: { action: "start_sync" } });
  app.onForeground();
  await flush();
  assert.equal(state.deadline, state.now + 180000);
  assert.equal(returns, 3);
  app.onNewWant({});
  app.onForeground();
  await flush();
  assert.equal(returns, 3);
  app.onDestroy();
  assert.equal(state.deadline, 0);
});

test("unavailable change counter and failed retry probe do not publish stale data", async () => {
  const { state, start, step, copy } = setup();
  state.count = 7;
  await start();
  state.count = 0;
  await step(1500);
  assert.equal(state.captures, 0);
  state.count = 7;
  state.failUpload = true;
  await copy("new phone copy");
  state.fetchCode = 500;
  state.failUpload = false;
  await step(3000);
  assert.equal(state.uploads.length, 1);
  state.remote = { device: "desktop", text: "newer", timestamp: state.now };
  await step(6000);
  await step(1500);
  assert.equal(state.uploads.length, 1);
  assert.equal(state.text, "newer");
});

test("short quota counts only background intervals without extending the original end", async () => {
  const { manager, state, start, step } = setup();
  state.quota = 21000;
  await start();
  const end = state.now + 180000;
  await step(45000);
  assert.equal(state.deadline, end);
  manager.setForeground(false);
  assert.equal(state.deadline, state.now + 21000);
  await step(6000);
  manager.setForeground(true);
  assert.equal(state.deadline, end);
  await step(120000);
  manager.setForeground(false);
  assert.equal(state.deadline, end);
  await step(9000);
  assert.equal(state.deadline, 0);
  assert.equal(state.shortRequests, 1);
});

test("system suspension and short-task background expiry end all transfers", async () => {
  for (const continuous of [true, false]) {
    const { manager, state, start, step, suspendContinuousTask } = setup();
    state.continuousTaskAllowed = continuous;
    await start();
    manager.setForeground(false);
    const reads = state.reads;
    if (continuous) {
      suspendContinuousTask();
    } else {
      state.expire();
    }
    await step(5000);
    assert.equal(state.deadline, 0);
    assert.equal(state.reads, reads);
    assert.equal(state.shortRequests ?? 0, continuous ? 0 : 1);
    assert.equal(state.continuousTaskStops.length, continuous ? 1 : 0);
  }
});
