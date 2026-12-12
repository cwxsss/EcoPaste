import { convertFileSrc } from "@tauri-apps/api/core";
import { useUnmount } from "ahooks";
import { type FC, type ImgHTMLAttributes, useRef, useState } from "react";
import { cn } from "@/utils/cn";

interface AssetImageProps
  extends Omit<ImgHTMLAttributes<HTMLImageElement>, "src"> {
  src?: string | null;
  protocol?: string;
}

const RETRY_DELAYS = [80, 240];

/**
 * 以资源地址隔离重试状态，虚拟列表复用卡片时取消旧图片的重试。
 */
const AssetImage: FC<AssetImageProps> = (props) => {
  const { protocol, src, ...rest } = props;
  if (!src) return null;

  const url = convertFileSrc(src, protocol);
  return <RetryableImage key={url} src={url} {...rest} />;
};

/**
 * 短暂的文件占用或 WebView 负缓存可能使首次加载失败，最多补试两次。
 */
const RetryableImage: FC<ImgHTMLAttributes<HTMLImageElement>> = (props) => {
  const { alt, className, onError, src, ...rest } = props;
  const [attempt, setAttempt] = useState(0);
  const timer = useRef<number | null>(null);

  useUnmount(() => {
    if (timer.current !== null) window.clearTimeout(timer.current);
  });

  const handleError: NonNullable<typeof onError> = (event) => {
    if (timer.current !== null) return;
    if (attempt >= RETRY_DELAYS.length) {
      onError?.(event);
      return;
    }

    timer.current = window.setTimeout(() => {
      timer.current = null;
      setAttempt(attempt + 1);
    }, RETRY_DELAYS[attempt]);
  };

  return (
    <img
      alt={alt}
      onError={handleError}
      src={attempt ? `${src}?retry=${attempt}` : src}
      {...rest}
      className={cn("pointer-events-none", className)}
    />
  );
};

export default AssetImage;
