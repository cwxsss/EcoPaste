import FormExtensionAbility from '@ohos.app.form.FormExtensionAbility';
import formBindingData from '@ohos.app.form.formBindingData';
import formInfo from '@ohos.app.form.formInfo';
import Want from '@ohos.app.ability.Want';

export default class EntryFormAbility extends FormExtensionAbility {
  onAddForm(want: Want): formBindingData.FormBindingData {
    const dimension = want.parameters?.[formInfo.FormParam.DIMENSION_KEY] as number;
    const data: Record<string, Object> = {
      'dimension': dimension || formInfo.FormDimension.Dimension_1_2
    };
    return formBindingData.createFormBindingData(data);
  }
}
