import bundleManager from '@ohos.bundle.bundleManager';
import promptAction from '@ohos.promptAction';
import { SyncManager, SyncStatus } from '../services/SyncManager';
import { PreferenceManager, WebDavConfig } from '../services/PreferenceManager';
import { WebDavService } from '../services/WebDavService';

const IDLE_STATUS: SyncStatus = {
  deadline: 0,
  syncing: false,
  message: '打开应用即可自动同步 3 分钟',
  lastSyncTime: 0,
  sourceDevice: '',
  background: '',
  canRead: false
};

@Entry
@Component
struct Index {
  @State appVersion: string = '';
  @State syncStatus: SyncStatus = IDLE_STATUS;
  @State remainingSeconds: number = 0;
  @State config: WebDavConfig = {
    endpoint: '',
    username: '',
    password: '',
    remoteDir: '/EcoPaste/'
  };
  @State isConfigOpen: boolean = false;
  @State isTesting: boolean = false;
  @State isSaving: boolean = false;

  private syncManager: SyncManager = SyncManager.getInstance();
  private prefManager: PreferenceManager = PreferenceManager.getInstance();
  private countdownTimer: number = -1;

  private statusCallback = (status: SyncStatus): void => {
    this.syncStatus = status;
    this.updateRemainingSeconds();
  };

  aboutToAppear(): void {
    this.syncManager.addListener(this.statusCallback);
    this.startCountdown();
    this.loadSavedConfig();
    this.loadAppVersion();
  }

  aboutToDisappear(): void {
    this.syncManager.removeListener(this.statusCallback);
    if (this.countdownTimer !== -1) {
      clearInterval(this.countdownTimer);
      this.countdownTimer = -1;
    }
  }

  private startCountdown(): void {
    if (this.countdownTimer !== -1) {
      clearInterval(this.countdownTimer);
    }
    this.countdownTimer = setInterval(() => {
      this.updateRemainingSeconds();
    }, 1000);
  }

  private updateRemainingSeconds(): void {
    if (!this.syncStatus.deadline) {
      this.remainingSeconds = 0;
      return;
    }
    const seconds = Math.max(0, Math.ceil((this.syncStatus.deadline - new Date().getTime()) / 1000));
    this.remainingSeconds = seconds;
  }

  private async loadAppVersion(): Promise<void> {
    try {
      const info = await bundleManager.getBundleInfoForSelf(bundleManager.BundleFlag.GET_BUNDLE_INFO_DEFAULT);
      if (info.versionName) {
        this.appVersion = info.versionName;
      }
    } catch (e) {
      // 使用构建版本作为回退值。
    }
  }

  private async loadSavedConfig(): Promise<void> {
    const saved = await this.prefManager.loadConfig();
    this.config = saved;
    this.isConfigOpen = !saved.endpoint;
  }

  private async startSession(): Promise<void> {
    await this.syncManager.startSession();
  }

  private async stopSession(): Promise<void> {
    await this.syncManager.stopSession();
  }

  private async saveConfig(): Promise<void> {
    if (this.syncStatus.deadline > new Date().getTime()) {
      this.showToast('同步进行中，请结束本次同步后再修改配置');
      return;
    }
    this.isSaving = true;
    try {
      await this.prefManager.saveConfig(this.config);
      this.isConfigOpen = false;
      this.showToast('配置已保存');
      await this.startSession();
    } catch (err) {
      this.showToast('保存失败，请重试');
    } finally {
      this.isSaving = false;
    }
  }

  private async testConnection(): Promise<void> {
    this.isTesting = true;
    try {
      const service = new WebDavService(
        this.config.endpoint,
        this.config.username,
        this.config.password,
        this.config.remoteDir
      );
      const result = await service.testConnection();
      this.showToast(result.message);
    } catch (err) {
      this.showToast('测试失败，请检查服务器地址');
    } finally {
      this.isTesting = false;
    }
  }

  private showToast(message: string): void {
    try {
      promptAction.showToast({ message, duration: 2000 });
    } catch (e) {
      // Toast 失败不影响同步状态。
    }
  }

  private remainingLabel(): string {
    if (this.remainingSeconds <= 0) {
      return '未启动';
    }
    const minutes = Math.floor(this.remainingSeconds / 60);
    const seconds = this.remainingSeconds % 60;
    return `${minutes}:${seconds.toString().padStart(2, '0')}`;
  }

  private lastSyncLabel(): string {
    if (!this.syncStatus.lastSyncTime) {
      return '等待同步';
    }
    return new Date(this.syncStatus.lastSyncTime).toLocaleTimeString();
  }

  build() {
    Column() {
      Row() {
        Row({ space: 10 }) {
          Image($r('app.media.icon')).width(38).height(38).borderRadius(10);
          Column() {
            Row({ space: 6 }) {
              Text('EcoPaste').fontSize(19).fontWeight(FontWeight.Bold).fontColor('#182431');
              Text(this.appVersion ? `v${this.appVersion}` : '').fontSize(10).fontColor('#0A59F7').backgroundColor('#E8F3FF')
                .padding({ left: 6, right: 6, top: 2, bottom: 2 }).borderRadius(4);
            }
            Text('3 分钟双向剪贴板同步').fontSize(12).fontColor('#7E868E').margin({ top: 3 });
          }
        }
        Text(this.remainingSeconds > 0 ? `剩余 ${this.remainingLabel()}` : '已停止')
          .fontSize(12).fontColor(this.remainingSeconds > 0 ? '#00A870' : '#8F959E')
          .backgroundColor(this.remainingSeconds > 0 ? '#EAFBF4' : '#F2F3F5')
          .padding({ left: 9, right: 9, top: 5, bottom: 5 }).borderRadius(14);
      }
      .width('100%').justifyContent(FlexAlign.SpaceBetween).padding({ left: 16, right: 16, top: 14, bottom: 12 });

      Scroll() {
        Column({ space: 14 }) {
          Column() {
            Text(this.remainingSeconds > 0 ? (this.syncStatus.canRead ? '双向同步中' : '仅接收电脑文本') : '准备同步')
              .fontSize(21).fontWeight(FontWeight.Bold).fontColor('#182431');
            Text(this.remainingSeconds > 0 ? `电脑 ⇄ 手机 · ${this.remainingLabel()} 后自动结束` : '启动后先接收电脑最新文本，随后同步两端新复制的文本')
              .fontSize(13).fontColor('#646A73').margin({ top: 7 }).textAlign(TextAlign.Center);

            Row({ space: 10 }) {
              Button(this.remainingSeconds > 0 ? '停止同步' : '启动同步')
                .enabled(this.remainingSeconds > 0 || (!this.syncStatus.syncing && !this.isSaving && !this.isTesting))
                .layoutWeight(1).height(44).fontSize(15).fontWeight(FontWeight.Medium)
                .backgroundColor(this.remainingSeconds > 0 ? '#FDECEC' : '#0A59F7')
                .fontColor(this.remainingSeconds > 0 ? '#D9363E' : '#FFFFFF')
                .onClick(() => { if (this.remainingSeconds > 0) { this.stopSession(); } else { this.startSession(); } });
            }.width('100%').margin({ top: 18 });

            if (this.syncStatus.background) {
              Text(this.syncStatus.background).fontSize(12).fontColor('#43627A').margin({ top: 12 }).textAlign(TextAlign.Center);
            }
            Text(this.syncStatus.message).fontSize(12).fontColor('#646A73').margin({ top: 12 }).textAlign(TextAlign.Center);
            Text(`${this.syncStatus.sourceDevice || '最近同步'} · ${this.lastSyncLabel()}`).fontSize(11).fontColor('#8F959E').margin({ top: 5 });
          }
          .width('100%').padding(20).borderRadius(18).backgroundColor('#FFFFFF')
          .shadow({ radius: 8, color: '#0A000000', offsetY: 2 });

          Column() {
            Row() {
              Text('WebDAV 配置').fontSize(15).fontWeight(FontWeight.Bold).fontColor('#1F2329');
              Text(this.isConfigOpen ? '收起 ▲' : '展开 ▼').fontSize(13).fontColor('#0A59F7')
                .onClick(() => { this.isConfigOpen = !this.isConfigOpen; });
            }.width('100%').justifyContent(FlexAlign.SpaceBetween);
            if (this.isConfigOpen) {
              Column({ space: 12 }) {
                TextInput({ text: this.config.endpoint, placeholder: '服务器地址，如 https://dav.example.com/webdav/' })
                  .height(42).fontSize(14).borderRadius(8).backgroundColor('#F5F6F7')
                  .enabled(this.remainingSeconds <= 0).onChange((value: string) => { this.config.endpoint = value; });
                Row({ space: 10 }) {
                  TextInput({ text: this.config.username, placeholder: '用户名' }).layoutWeight(1).height(42).fontSize(14)
                    .borderRadius(8).backgroundColor('#F5F6F7').enabled(this.remainingSeconds <= 0)
                    .onChange((value: string) => { this.config.username = value; });
                  TextInput({ text: this.config.password, placeholder: '密码 / Token' }).layoutWeight(1).height(42).fontSize(14)
                    .type(InputType.Password).borderRadius(8).backgroundColor('#F5F6F7').enabled(this.remainingSeconds <= 0)
                    .onChange((value: string) => { this.config.password = value; });
                }.width('100%');
                TextInput({ text: this.config.remoteDir, placeholder: '远端目录 /EcoPaste/' }).height(42).fontSize(14)
                  .borderRadius(8).backgroundColor('#F5F6F7').enabled(this.remainingSeconds <= 0)
                  .onChange((value: string) => { this.config.remoteDir = value; });
                Row({ space: 10 }) {
                  Button(this.isTesting ? '测试中...' : '测试连接').layoutWeight(1).height(40).fontSize(13)
                    .backgroundColor('#F0F2F5').fontColor('#1F2329').enabled(!this.isTesting && this.remainingSeconds <= 0)
                    .onClick(() => { this.testConnection(); });
                  Button(this.isSaving ? '保存中...' : '保存配置').layoutWeight(1).height(40).fontSize(13)
                    .backgroundColor('#0A59F7').fontColor('#FFFFFF').enabled(!this.isSaving && this.remainingSeconds <= 0)
                    .onClick(() => { this.saveConfig(); });
                }.width('100%');
              }.margin({ top: 12 });
            }
          }.width('100%').padding(16).borderRadius(16).backgroundColor('#FFFFFF');

          Column({ space: 8 }) {
            Text('同步范围').fontSize(14).fontWeight(FontWeight.Bold).fontColor('#1F2329');
            Text('仅同步文本，新内容会替换另一台设备的剪贴板。到时自动停止，后台时长以系统实际分配为准。').fontSize(12).fontColor('#646A73').lineHeight(18);
            Text('手机复制后自动发送。若系统限制后台读取，需在倒计时内切回 EcoPaste，应用会自动补发。').fontSize(12).fontColor('#646A73').lineHeight(18);
            if (this.remainingSeconds > 0 && !this.syncStatus.canRead) {
              Text('请在系统设置中允许读取剪贴板，下次启动同步时生效。').fontSize(12).fontColor('#925500').lineHeight(18);
            }
          }.width('100%').padding(15).borderRadius(14).backgroundColor('#F8F9FB');
        }.padding({ left: 16, right: 16, bottom: 24 });
      }.layoutWeight(1);
    }.width('100%').height('100%').backgroundColor('#F1F3F5');
  }
}
