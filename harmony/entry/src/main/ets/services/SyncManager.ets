import wantAgent from '@ohos.app.ability.wantAgent';
import notificationManager from '@ohos.notificationManager';
import pasteboard from '@ohos.pasteboard';
import common from '@ohos.app.ability.common';
import abilityAccessCtrl from '@ohos.abilityAccessCtrl';
import backgroundTaskManager from '@ohos.resourceschedule.backgroundTaskManager';
import { WebDavService } from './WebDavService';
import { PreferenceManager } from './PreferenceManager';
import { updateSyncWidget } from './SyncWidget';

const SESSION_MS = 180000;
const POLL_MS = 1500;
const FINISHED = '本次同步已结束';

export interface SyncStatus {
  deadline: number;
  syncing: boolean;
  message: string;
  lastSyncTime: number;
  sourceDevice: string;
  canRead: boolean;
  background: string;
}

export type StatusListener = (status: SyncStatus) => void;

/** 所有异步回调绑定到这一轮会话，旧请求不能更新下一轮状态。 */
class SyncSession {
  client: WebDavService;
  deadline: number;
  sessionEnd: number;
  taskId: number = -1;
  notificationId: number = -1;
  transfers: number = 0;
  requestId: number = -1;
  remainingQuota: number = 0;
  backgroundSince: number = -1;
  timer: number = -1;
  expiry: number = -1;
  busy: boolean = false;
  writing: boolean = false;
  canRead: boolean = false;
  changeCount: number;
  localChange: boolean = false;
  deferredCount: number = -1;
  pendingText: string = '';
  pendingTime: number = 0;
  lastDesktopTime: number = 0;
  failures: number = 0;

  constructor(client: WebDavService, deadline: number, count: number) {
    this.client = client;
    this.deadline = deadline;
    this.sessionEnd = deadline;
    this.changeCount = count;
  }
}

export class SyncManager {
  private static instance: SyncManager | null = null;
  private context: common.UIAbilityContext | null = null;
  private session: SyncSession | null = null;
  private serial: number = 0;
  private starting: boolean = false;
  private foreground: boolean = false;
  private hasWatcher: boolean = false;
  private listeners: StatusListener[] = [];
  private status: SyncStatus = {
    deadline: 0, syncing: false, lastSyncTime: 0, sourceDevice: '',
    background: '', canRead: false, message: '打开应用即可自动同步 3 分钟'
  };

  public static getInstance(): SyncManager {
    if (!SyncManager.instance) SyncManager.instance = new SyncManager();
    return SyncManager.instance;
  }

  public async init(context: common.UIAbilityContext): Promise<void> {
    this.context = context;
    await PreferenceManager.getInstance().init(context);
    if (!this.session) this.refreshWidget(0);
  }

  public addListener(listener: StatusListener): void {
    this.listeners.push(listener);
    listener(this.status);
  }

  public removeListener(listener: StatusListener): void {
    const index = this.listeners.indexOf(listener);
    if (index >= 0) this.listeners.splice(index, 1);
  }

  private refreshWidget(deadline: number): void {
    updateSyncWidget(deadline);
  }

  private notify(message: string, syncing: boolean = false, source: string = ''): void {
    this.status = {
      deadline: this.session ? this.session.deadline : 0,
      canRead: this.session ? this.session.canRead : false,
      background: this.session ? this.backgroundLabel(this.session) : '',
      syncing: syncing,
      message: message,
      sourceDevice: source || this.status.sourceDevice,
      lastSyncTime: source ? Date.now() : this.status.lastSyncTime
    };
    if (source && this.session && this.session.taskId >= 0) {
      this.session.transfers++;
      this.updateNotification(this.session);
    }
    this.listeners.forEach((listener: StatusListener) => {
      listener(this.status);
    });
  }

  public isRunning(): boolean {
    return this.session !== null && this.active(this.session);
  }

  public canReturnToDesktop(): boolean {
    const s = this.session;
    return s !== null && (s.taskId >= 0 || s.requestId >= 0) && this.active(s);
  }

  /** 定时器可能受系统挂起影响，每次产生外部副作用前都重新核对截止时间。 */
  private active(s: SyncSession): boolean {
    if (s !== this.session) return false;
    if (Date.now() < s.deadline) return true;
    this.stopSession(FINISHED);
    return false;
  }

  private async requestRead(): Promise<boolean> {
    if (!this.context || !this.foreground) return false;
    try {
      const result = await abilityAccessCtrl.createAtManager().requestPermissionsFromUser(
        this.context, ['ohos.permission.READ_PASTEBOARD']);
      return result.authResults[0] === 0;
    } catch (err) {
      return false;
    }
  }

  /** 打开应用和桌面卡片共用一轮会话，重复启动不延长时限。空闲时不读取剪贴板，也不访问服务器。 */
  public async startSession(): Promise<void> {
    if (this.starting || this.isRunning() || !this.context) return;
    const token = ++this.serial;
    this.starting = true;
    this.notify('正在准备同步…', true);
    try {
      const config = await PreferenceManager.getInstance().loadConfig();
      if (token !== this.serial) return;
      if (!config.endpoint.trim()) {
        this.notify('请先保存 WebDAV 服务器配置');
        return;
      }
      const allowed = await this.requestRead();
      if (token !== this.serial) return;
      const client = new WebDavService(config.endpoint, config.username, config.password, config.remoteDir);
      const board = pasteboard.getSystemPasteboard();
      const s = new SyncSession(client, Date.now() + SESSION_MS, board.getChangeCount());
      s.canRead = allowed;
      this.session = s;
      this.scheduleExpiry(s);
      await this.requestTransfer(s, this.context);
      if (!this.active(s)) return;
      if (s.taskId < 0) this.requestTime(s);
      if (!this.foreground && !this.enterBackground(s)) return;
      if (allowed) this.watch();
      this.refreshWidget(s.deadline);
      this.notify(this.readyMessage(s));
      this.exchange(s);
    } catch (err) {
      if (token === this.serial) await this.stopSession('无法启动同步，请检查配置与系统权限');
    } finally {
      if (token === this.serial) this.starting = false;
    }
  }

  /** WebDAV 使用非托管 HTTP 上传和下载。只在本次同步期间保留一个可见的数据传输任务。 */
  private async requestTransfer(s: SyncSession, context: common.UIAbilityContext): Promise<void> {
    try {
      const agent = await wantAgent.getWantAgent({
        wants: [{ bundleName: 'com.ecopaste.harmony', abilityName: 'EntryAbility',
          parameters: { action: 'show_sync' } }],
        operationType: wantAgent.OperationType.START_ABILITY,
        requestCode: 101,
        wantAgentFlags: [wantAgent.WantAgentFlags.UPDATE_PRESENT_FLAG]
      });
      if (!this.active(s)) return;
      const request = new backgroundTaskManager.ContinuousTaskRequest();
      request.backgroundTaskModes = [backgroundTaskManager.BackgroundTaskMode.MODE_DATA_TRANSFER];
      request.backgroundTaskSubmodes = [backgroundTaskManager.BackgroundTaskSubmode.SUBMODE_LIVE_VIEW_NOTIFICATION];
      request.wantAgent = agent;
      const result = await backgroundTaskManager.startBackgroundRunning(context, request);
      const id = result.continuousTaskId;
      if (id === undefined || id < 0) return;
      if (!this.active(s)) {
        await this.endTransfer(context, id);
        return;
      }
      s.taskId = id;
      s.notificationId = result.notificationId;
      backgroundTaskManager.on('continuousTaskCancel', this.cancelled);
      backgroundTaskManager.on('continuousTaskSuspend', this.suspended);
      this.updateNotification(s);
    } catch (err) {
      if (s.taskId >= 0) {
        const id = s.taskId;
        s.taskId = -1;
        this.removeTaskListeners();
        await this.endTransfer(context, id);
      }
    }
  }

  /** 只更新系统为本轮创建的实况窗，不在锁屏显示剪贴板内容。 */
  private async updateNotification(s: SyncSession): Promise<void> {
    if (s.notificationId < 0 || s.taskId < 0 || !this.active(s)) return;
    try {
      const end = new Date(s.sessionEnd);
      const time = end.getHours().toString().padStart(2, '0') + ':' +
        end.getMinutes().toString().padStart(2, '0') + ':' + end.getSeconds().toString().padStart(2, '0');
      await notificationManager.publish({
        id: s.notificationId,
        notificationSlotType: notificationManager.SlotType.LIVE_VIEW,
        updateOnly: true,
        isAlertOnce: true,
        tapDismissed: false,
        content: {
          notificationContentType: notificationManager.ContentType.NOTIFICATION_CONTENT_SYSTEM_LIVE_VIEW,
          systemLiveView: {
            typeCode: 8,
            title: 'EcoPaste 剪贴板同步',
            text: '已同步 ' + s.transfers + ' 条 · ' + time + ' 结束'
          }
        }
      });
    } catch (err) {
      // 部分系统仅显示系统任务通知，不支持应用更新实况窗。
    }
  }

  private cancelled = (info: backgroundTaskManager.ContinuousTaskCancelInfo): void => {
    const s = this.session;
    if (!s || s.taskId < 0 || info.id !== s.taskId) return;
    this.removeTaskListeners();
    s.taskId = -1;
    this.stopSession('后台任务已取消，同步已停止');
  };

  private suspended = (info: backgroundTaskManager.ContinuousTaskSuspendInfo): void => {
    const s = this.session;
    if (!s || s.taskId < 0 || info.continuousTaskId !== s.taskId || info.suspendState === false) return;
    this.stopSession('系统已暂停后台传输，同步已结束');
  };

  private removeTaskListeners(): void {
    try {
      backgroundTaskManager.off('continuousTaskCancel', this.cancelled);
    } catch (err) {
      // 监听可能尚未注册。
    }
    try {
      backgroundTaskManager.off('continuousTaskSuspend', this.suspended);
    } catch (err) {
      // 不影响释放任务。
    }
  }

  private async endTransfer(context: common.UIAbilityContext, id: number): Promise<void> {
    try {
      await backgroundTaskManager.stopBackgroundRunning(context, id);
    } catch (err) {
      // 系统可能已在取消通知时回收此任务。
    }
  }

  /** 仅在未获批数据传输任务时尝试一次短时任务，不叠加使用两种配额。 */
  private requestTime(s: SyncSession): void {
    try {
      const info = backgroundTaskManager.requestSuspendDelay('限时双向同步剪贴板', () => {
        if (s !== this.session || s.requestId < 0) return;
        this.releaseTime(s);
        if (this.foreground) this.notify(this.readyMessage(s));
        else this.stopSession('系统后台时间已用完，同步已结束');
      });
      if (info.requestId < 0) return;
      s.requestId = info.requestId;
      s.remainingQuota = info.actualDelayTime;
      if (s.remainingQuota <= 0) this.releaseTime(s);
    } catch (err) {
      s.requestId = -1;
    }
  }

  /** 以用户启动时间为上限，短时配额只扣除实际退到后台的时间。 */
  private enterBackground(s: SyncSession): boolean {
    if (s.taskId >= 0 || s.backgroundSince >= 0) return true;
    if (s.requestId < 0 || s.remainingQuota <= 0) {
      this.stopSession('后台时间不可用，已停止同步');
      return false;
    }
    s.backgroundSince = Date.now();
    s.deadline = Math.min(s.sessionEnd, s.backgroundSince + s.remainingQuota);
    this.scheduleExpiry(s);
    return true;
  }

  private scheduleExpiry(s: SyncSession): void {
    clearTimeout(s.expiry);
    s.expiry = setTimeout(() => {
      if (s === this.session) this.stopSession(s.deadline < s.sessionEnd ? '后台时间已用完，同步已结束' : FINISHED);
    }, Math.max(0, s.deadline - Date.now()));
  }

  private backgroundLabel(s: SyncSession): string {
    if (s.taskId >= 0) return '后台数据传输中 · 移除任务通知即可停止';
    if (s.requestId < 0) return '后台不可用，请保持应用在前台';
    return '短时后台可用约 ' + Math.ceil(s.remainingQuota / 1000) + ' 秒';
  }

  private releaseTime(s: SyncSession): void {
    if (s.requestId < 0) return;
    try {
      backgroundTaskManager.cancelSuspendDelay(s.requestId);
    } catch (err) {
      // 系统可能已经回收了配额。
    }
    s.requestId = -1;
  }

  private watch(): void {
    if (this.hasWatcher) return;
    try {
      pasteboard.getSystemPasteboard().on('update', this.changed);
      this.hasWatcher = true;
    } catch (err) {
      this.hasWatcher = false;
    }
  }

  private readyMessage(s: SyncSession): string {
    if (s.taskId < 0 && s.requestId < 0) return '当前仅支持前台同步';
    if (!s.canRead) return '仅接收电脑文本，允许读取剪贴板后可发送';
    return '双向同步已启动，等待复制文本';
  }

  public async stopSession(message: string = '已停止同步'): Promise<void> {
    ++this.serial;
    this.starting = false;
    const s = this.session;
    this.session = null;
    if (s) {
      clearTimeout(s.expiry);
      clearTimeout(s.timer);
      s.pendingText = '';
      this.releaseTime(s);
      if (this.hasWatcher) {
        this.hasWatcher = false;
        try {
          pasteboard.getSystemPasteboard().off('update', this.changed);
        } catch (err) {
          // 销毁窗口时系统可能已经移除监听。
        }
      }
      s.client.cancel();
    }
    this.notify(message);
    this.refreshWidget(0);
    if (s && s.taskId >= 0 && this.context) {
      this.removeTaskListeners();
      const id = s.taskId;
      s.taskId = -1;
      await this.endTransfer(this.context, id);
    }
  }

  /** 切回前台时先处理手机在其他应用中的复制，避免旧云端内容覆盖它。 */
  public setForeground(value: boolean): void {
    this.foreground = value;
    const s = this.session;
    if (!s || !this.active(s)) return;
    if (!value) {
      if (this.starting || !this.enterBackground(s)) return;
      this.refreshWidget(s.deadline);
      return;
    }
    if (s.backgroundSince >= 0) {
      s.remainingQuota = Math.max(0, s.remainingQuota - Math.max(0, Date.now() - s.backgroundSince));
      s.backgroundSince = -1;
      s.deadline = s.sessionEnd;
      this.scheduleExpiry(s);
      this.refreshWidget(s.deadline);
      this.notify(this.status.message);
    }
    if (!this.starting) {
      s.deferredCount = -1;
      this.changed();
    }
  }

  private changed = (): void => {
    const s = this.session;
    if (!s || !this.active(s) || s.writing || !s.canRead) return;
    if (this.hasNewCopy(s)) this.exchange(s);
  };

  /** 后台可能漏掉 update 通知。只比对变化计数，受限的同一份内容等回前台再读。 */
  private hasNewCopy(s: SyncSession): boolean {
    if (!s.canRead) return false;
    const count = pasteboard.getSystemPasteboard().getChangeCount();
    // 系统查询失败也会返回 0，不能把它当成一次复制。
    if (count === 0 || count === s.changeCount || count === s.deferredCount) return false;
    s.localChange = true;
    return true;
  }

  /** 仅在有新复制内容时读取，启动前的手机剪贴板不会自动上传。 */
  private async capture(s: SyncSession): Promise<void> {
    const board = pasteboard.getSystemPasteboard();
    const count = board.getChangeCount();
    s.localChange = false;
    if (count === 0 || count === s.changeCount) return;
    s.deferredCount = -1;
    s.pendingText = '';
    try {
      const data = await board.getData();
      if (!this.active(s)) return;
      if (count !== board.getChangeCount()) {
        s.localChange = true;
        return;
      }
      s.localChange = false;
      const text = data.getPrimaryText();
      if (!text || !text.trim()) {
        if (this.foreground) {
          s.changeCount = count;
          this.notify('没有可发送的文本');
        } else {
          s.deferredCount = count;
          this.notify('后台读取受限，切回应用后自动补发');
        }
        return;
      }
      s.changeCount = count;
      s.pendingText = text;
      s.pendingTime = Math.max(Date.now(), s.pendingTime + 1, s.lastDesktopTime + 1);
    } catch (err) {
      if (!this.active(s)) return;
      s.deferredCount = count;
      this.notify('暂时无法读取，切回应用后自动补发');
    }
  }

  /** 串行发送与接收，更新中的本地复制优先于迟到的 GET。 */
  private async exchange(s: SyncSession): Promise<void> {
    if (!this.active(s) || s.busy) return;
    clearTimeout(s.timer);
    s.busy = true;
    try {
      if (s.localChange || this.hasNewCopy(s)) {
        await this.capture(s);
        if (!this.active(s) || s.localChange || !s.pendingText) return;
      }
      if (s.deferredCount >= 0) return;
      if (s.pendingText) {
        if (s.failures > 0) {
          const latest = await s.client.fetchLiveText();
          if (!this.active(s) || s.localChange) return;
          if (!latest && s.client.getLastFetchCode() !== 404) {
            this.retry(s, s.client.failureMessage(s.client.getLastFetchCode()));
            return;
          }
          if (latest && latest.device === 'desktop' && latest.timestamp > s.pendingTime) {
            s.pendingText = '';
            s.failures = 0;
            this.notify('电脑有更新的复制，正在接收');
            return;
          }
        }
        const result = await s.client.uploadLiveText(s.pendingText, s.pendingTime);
        if (!this.active(s)) return;
        if (!result.success) {
          this.retry(s, result.message || '发送失败');
          return;
        }
        s.pendingText = '';
        s.failures = 0;
        this.notify('手机文本已上传', false, '手机 → 电脑');
        return;
      }
      const board = pasteboard.getSystemPasteboard();
      const payload = await s.client.fetchLiveText();
      if (!this.active(s) || s.localChange) return;
      if (!payload && s.client.getLastFetchCode() !== 404) {
        this.retry(s, s.client.failureMessage(s.client.getLastFetchCode()));
        return;
      }
      if (s.failures > 0) this.notify(this.readyMessage(s));
      s.failures = 0;
      if (!payload || payload.device !== 'desktop' || payload.timestamp <= Math.max(s.lastDesktopTime, s.pendingTime)) return;
      // 未读出的手机新内容应留给前台发送，不能被网络返回的旧值覆盖。
      if (this.hasNewCopy(s)) return;
      s.writing = true;
      const data = pasteboard.createData(pasteboard.MIMETYPE_TEXT_PLAIN, payload.text);
      await board.setData(data);
      if (!this.active(s)) return;
      s.changeCount = board.getChangeCount();
      s.lastDesktopTime = payload.timestamp;
      this.notify('电脑文本已写入手机，可直接粘贴', false, '电脑 → 手机');
    } catch (err) {
      if (this.active(s)) this.retry(s, '剪贴板暂不可用');
    } finally {
      s.writing = false;
      s.busy = false;
      if (this.active(s)) {
        const delay = s.localChange ? 0 : Math.min(POLL_MS * Math.pow(2, s.failures), 10000);
        s.timer = setTimeout(() => {
          this.exchange(s);
        }, delay);
      }
    }
  }

  private retry(s: SyncSession, message: string): void {
    s.failures = Math.min(3, s.failures + 1);
    this.notify(message + '，稍后重试');
  }
}
