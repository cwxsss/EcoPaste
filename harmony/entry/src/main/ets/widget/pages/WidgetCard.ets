let storage = LocalStorage.getShared();

@Entry(storage)
@Component
struct WidgetCard {
  @LocalStorageProp('dimension') dimension: number = 1;
  @LocalStorageProp('syncSub') syncSub: string = '3 分钟双向同步';
  @LocalStorageProp('syncActive') syncActive: boolean = false;

  @Builder
  private actionButton(label: string, color: string, action: string) {
    Column() {
      Text(label).fontSize(this.dimension === 2 ? 17 : 16).fontWeight(FontWeight.Bold).fontColor(color)
    }
    .layoutWeight(1)
    .height('100%')
    .justifyContent(FlexAlign.Center)
    .onClick(() => {
      postCardAction(this, {
        action: 'router',
        abilityName: 'EntryAbility',
        params: { action: action }
      });
    })
  }

  build() {
    Column() {
      if (this.dimension === 2) {
        Text('EcoPaste').fontSize(15).fontColor('#142A46').fontWeight(FontWeight.Bold)
          .width('100%').padding({ left: 16, top: 14 })
        Blank()
        Text(this.syncActive ? '同步中' : '电脑 ⇄ 手机').fontSize(19).fontWeight(FontWeight.Medium)
          .fontColor(this.syncActive ? '#10765D' : '#142A46')
        Blank()
      }
      Row() {
        if (this.syncActive) {
          this.actionButton('停止同步', '#B6323F', 'stop_sync')
        } else {
          this.actionButton('启动同步', '#0958D9', 'start_sync')
        }
      }.width('100%').height(this.dimension === 2 ? 42 : 32)
      Text(this.syncSub).fontSize(11).fontColor('#506581').margin({ bottom: this.dimension === 2 ? 14 : 4 })
    }
    .width('100%').height('100%').backgroundColor('#F2F7FF').borderRadius(20)
    .justifyContent(FlexAlign.Center)
  }
}
