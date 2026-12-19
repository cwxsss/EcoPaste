import http from '@ohos.net.http';
import util from '@ohos.util';

export interface LivePayload {
  text: string;
  device: string;
  timestamp: number;
}

export interface TestResult {
  success: boolean;
  message: string;
}

export interface UploadResult {
  success: boolean;
  message?: string;
}

export class WebDavService {
  private endpoint: string = '';
  private authHeader: string = '';
  private remoteDir: string = 'EcoPaste';
  private lastFetchCode: number = 0;
  private activeClient: http.HttpRequest | null = null;

  constructor(endpoint: string, username: string, password: string, remoteDir: string) {
    this.updateConfig(endpoint, username, password, remoteDir);
  }

  public getLastFetchCode(): number {
    return this.lastFetchCode;
  }

  public updateConfig(endpoint: string, username: string, password: string, remoteDir: string): void {
    let ep = endpoint.trim();
    if (ep && !ep.startsWith('http://') && !ep.startsWith('https://')) {
      ep = 'https://' + ep;
    }
    if (ep && !ep.endsWith('/')) {
      ep += '/';
    }
    this.endpoint = ep;

    let dir = remoteDir.trim();
    while (dir.startsWith('/')) {
      dir = dir.substring(1);
    }
    while (dir.endsWith('/')) {
      dir = dir.substring(0, dir.length - 1);
    }
    this.remoteDir = dir.length > 0 ? dir : 'EcoPaste';

    if (username || password) {
      const helper = new util.Base64Helper();
      const textEncoder = new util.TextEncoder();
      const bytes = textEncoder.encodeInto(`${username.trim()}:${password}`);
      const base64Str = helper.encodeToStringSync(bytes);
      this.authHeader = `Basic ${base64Str}`;
    } else {
      this.authHeader = '';
    }
  }

  private getHeaders(contentType: string = ''): Record<string, string> {
    const headers: Record<string, string> = {};
    headers['Cache-Control'] = 'no-cache';
    if (contentType) {
      headers['Content-Type'] = contentType;
    }
    if (this.authHeader) {
      headers['Authorization'] = this.authHeader;
    }
    return headers;
  }

  public getLiveTextUrl(): string {
    const ep = this.endpoint.endsWith('/') ? this.endpoint.slice(0, -1) : this.endpoint;
    if (this.remoteDir && ep.endsWith('/' + this.remoteDir)) {
      return `${ep}/live_text.json`;
    }
    return `${this.endpoint}${this.remoteDir}/live_text.json`;
  }

  /** 本轮停止后，取消还在等待响应的请求。 */
  public cancel(): void {
    const client = this.activeClient;
    this.activeClient = null;
    if (client) client.destroy();
  }

  /** 每次传输独占一个 HTTP 实例，不缓存实时文件。 */
  private async request(method: http.RequestMethod, url: string, body: string = ''): Promise<http.HttpResponse> {
    const client = http.createHttp();
    this.activeClient = client;
    try {
      const options: http.HttpRequestOptions = {
        method: method,
        header: this.getHeaders(body ? 'application/json' : ''),
        usingCache: false,
        expectDataType: http.HttpDataType.STRING,
        connectTimeout: 5000,
        readTimeout: 5000
      };
      if (body) options.extraData = body;
      return await client.request(url, options);
    } finally {
      if (this.activeClient === client) this.cancel();
    }
  }

  /** 只读探测目标文件，不更改用户配置和远端内容。 */
  public async testConnection(): Promise<TestResult> {
    if (!this.endpoint) return { success: false, message: '请填写 WebDAV 服务器地址' };
    try {
      const res = await this.request(http.RequestMethod.GET, this.getLiveTextUrl());
      const code = res.responseCode;
      if (code === 404) {
        return { success: true, message: '服务器可达，未找到同步文件，请检查目录或先在电脑复制' };
      }
      if (code === 200 && this.parsePayload(res)) {
        return { success: true, message: '已读取同步文件' };
      }
      return { success: false, message: this.failureMessage(code) };
    } catch (err) {
      return { success: false, message: '连接失败，请检查网络和地址' };
    }
  }

  public failureMessage(code: number): string {
    if (code === 401) return '认证失败，请检查账号和密码';
    if (code === 403) return '没有同步目录的访问权限';
    if (code === 404 || code === 409) return '找不到同步目录，请检查 WebDAV 配置';
    if (code === 200) return '同步文件格式不正确';
    return code ? 'WebDAV 请求失败 (HTTP ' + code + ')' : '网络连接失败';
  }

  /** 校验共享文件，避免将登录页或损坏的 JSON 写入剪贴板。 */
  private parsePayload(response: http.HttpResponse): LivePayload | null {
    if (typeof response.result !== 'string') return null;
    try {
      const data = JSON.parse(response.result) as LivePayload;
      if (data && typeof data.text === 'string' && data.text.trim().length > 0 &&
        (data.device === 'desktop' || data.device === 'harmony') &&
        Number.isSafeInteger(data.timestamp) && data.timestamp > 0) {
        return data;
      }
    } catch (err) {
      return null;
    }
    return null;
  }

  /** 同一条复制的重试使用相同时间戳，便于电脑端去重。 */
  public async uploadLiveText(text: string, timestamp: number): Promise<UploadResult> {
    const payload: LivePayload = { text: text, device: 'harmony', timestamp: timestamp };
    try {
      const res = await this.request(http.RequestMethod.PUT, this.getLiveTextUrl(), JSON.stringify(payload));
      if (res.responseCode >= 200 && res.responseCode < 300) return { success: true };
      return { success: false, message: this.failureMessage(res.responseCode) };
    } catch (err) {
      return { success: false, message: '网络连接失败' };
    }
  }

  public async fetchLiveText(): Promise<LivePayload | null> {
    this.lastFetchCode = 0;
    try {
      const res = await this.request(http.RequestMethod.GET, this.getLiveTextUrl());
      this.lastFetchCode = res.responseCode;
      return res.responseCode === 200 ? this.parsePayload(res) : null;
    } catch (err) {
      return null;
    }
  }
}
