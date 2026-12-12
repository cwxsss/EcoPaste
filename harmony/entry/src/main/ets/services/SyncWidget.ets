import formBindingData from '@ohos.app.form.formBindingData';
import formProvider from '@ohos.app.form.formProvider';

let revision = 0;

/** 刷新系统登记的全部卡片，包括旧版升级前已添加的实例。 */
export async function updateSyncWidget(deadline: number): Promise<void> {
  const current = ++revision;
  try {
    const widgets = await formProvider.getPublishedRunningFormInfos();
    const end = new Date(deadline);
    const label = end.getHours().toString().padStart(2, '0') + ':' +
      end.getMinutes().toString().padStart(2, '0') + ':' + end.getSeconds().toString().padStart(2, '0');
    const data: Record<string, Object> = {
      'syncActive': deadline > Date.now(),
      'syncSub': deadline > Date.now() ? label + ' 结束' : '3 分钟双向同步'
    };
    for (const widget of widgets) {
      if (current !== revision) return;
      if (widget.formName !== 'WidgetCard') continue;
      try {
        await formProvider.updateForm(widget.formId, formBindingData.createFormBindingData(data));
      } catch (err) {
        // 卡片可能已从桌面移除。
      }
    }
  } catch (err) {
    // 桌面服务暂不可用时仍可在应用中操作。
  }
}
