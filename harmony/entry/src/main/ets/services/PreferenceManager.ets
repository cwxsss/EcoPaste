import preferences from '@ohos.data.preferences';
import common from '@ohos.app.ability.common';

export interface WebDavConfig {
  endpoint: string;
  username: string;
  password: string;
  remoteDir: string;
}

// 沿用已有账户和目录，旧版常驻开关保留在原存储中，不再触发后台同步。
const PREF_NAME = 'ecopaste_preferences';
const KEY_ENDPOINT = 'webdav_endpoint';
const KEY_USERNAME = 'webdav_username';
const KEY_PASSWORD = 'webdav_password';
const KEY_REMOTE_DIR = 'webdav_remote_dir';

export class PreferenceManager {
  private static instance: PreferenceManager | null = null;
  private pref: preferences.Preferences | null = null;

  public static getInstance(): PreferenceManager {
    if (!PreferenceManager.instance) {
      PreferenceManager.instance = new PreferenceManager();
    }
    return PreferenceManager.instance;
  }

  public async init(context: common.Context): Promise<void> {
    if (!this.pref) {
      this.pref = await preferences.getPreferences(context, PREF_NAME);
    }
  }

  public async loadConfig(): Promise<WebDavConfig> {
    if (!this.pref) {
      return {
        endpoint: '',
        username: '',
        password: '',
        remoteDir: '/EcoPaste/'
      };
    }

    const endpoint = (await this.pref.get(KEY_ENDPOINT, '')) as string;
    const username = (await this.pref.get(KEY_USERNAME, '')) as string;
    const password = (await this.pref.get(KEY_PASSWORD, '')) as string;
    const remoteDir = (await this.pref.get(KEY_REMOTE_DIR, '/EcoPaste/')) as string;

    return {
      endpoint,
      username,
      password,
      remoteDir
    };
  }

  public async saveConfig(config: WebDavConfig): Promise<void> {
    if (!this.pref) {
      throw new Error('无法保存配置，请重新打开应用');
    }

    await this.pref.put(KEY_ENDPOINT, config.endpoint);
    await this.pref.put(KEY_USERNAME, config.username);
    await this.pref.put(KEY_PASSWORD, config.password);
    await this.pref.put(KEY_REMOTE_DIR, config.remoteDir);
    await this.pref.flush();
  }
}

