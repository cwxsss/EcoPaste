import UIAbility from '@ohos.app.ability.UIAbility';
import Want from '@ohos.app.ability.Want';
import window from '@ohos.window';
import promptAction from '@ohos.promptAction';
import { SyncManager } from '../services/SyncManager';

export default class EntryAbility extends UIAbility {
  private manager: SyncManager = SyncManager.getInstance();
  private ready: boolean = false;
  private visible: boolean = false;
  private pendingAction: string = '';

  onCreate(want: Want): void {
    this.pendingAction = this.actionFrom(want) || 'open';
  }

  onNewWant(want: Want): void {
    this.pendingAction = this.actionFrom(want) || 'open';
    this.handleAction();
  }

  /** 桌面路由在不同系统版本中可能将参数放在 params 字符串内。 */
  private actionFrom(want: Want): string {
    if (!want.parameters) return '';
    if (typeof want.parameters['action'] === 'string') return want.parameters['action'] as string;
    const params = want.parameters['params'];
    if (!params) return '';
    try {
      const fields = typeof params === 'string' ? JSON.parse(params) as Record<string, string> :
        params as Record<string, string>;
      return fields['action'] || '';
    } catch (err) {
      return '';
    }
  }

  /** 冷启动和热启动都等到有前台窗口后才申请权限和后台时间。 */
  private async handleAction(): Promise<void> {
    if (!this.ready || !this.visible || !this.pendingAction) return;
    const action = this.pendingAction;
    this.pendingAction = '';
    if (action === 'show_sync') return;
    if (action === 'stop_sync') {
      await this.manager.stopSession();
    } else {
      await this.manager.startSession();
      if (action === 'open' || !this.manager.canReturnToDesktop()) return;
    }
    try {
      if (this.visible) await this.context.moveAbilityToBackground();
    } catch (err) {
      // 部分设备需要用户手动返回桌面。
    }
  }

  async onWindowStageCreate(windowStage: window.WindowStage): Promise<void> {
    try {
      await this.manager.init(this.context);
      await windowStage.loadContent('pages/Index');
      this.ready = true;
      await this.handleAction();
    } catch (err) {
      promptAction.showToast({ message: '无法加载同步配置，请重新打开应用' });
    }
  }

  onForeground(): void {
    this.visible = true;
    if (this.pendingAction !== 'stop_sync') this.manager.setForeground(true);
    this.handleAction();
  }

  onBackground(): void {
    this.visible = false;
    this.manager.setForeground(false);
  }

  onDestroy(): void {
    this.ready = false;
    this.manager.stopSession();
  }
}
