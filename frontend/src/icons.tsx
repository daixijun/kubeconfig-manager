import Icon from "@ant-design/icons";
import type { ComponentProps } from "react";
import type { SVGProps } from "react";

/**
 * 「日 + 月」结合的定制图标（跟随系统主题）：
 * 同一个圆的左半为实心半圆并配三道光芒（太阳），右半内嵌一弯月牙（月亮）。
 * 通过 antd Icon 的 component 机制接入，颜色 / 字号继承与其他 antd 图标一致。
 */
function SunMoonSvg(props: SVGProps<SVGSVGElement>) {
  return (
    <svg viewBox="0 0 1024 1024" width="1em" height="1em" fill="currentColor" aria-hidden="true" {...props}>
      {/* 左半：实心半圆（太阳面），右半：大弧进小弧回形成的一弯月牙 */}
      <path d="M512 268a244 244 0 0 0 0 488z" />
      <path d="M512 268a244 244 0 0 1 0 488 270 270 0 0 0 0-488z" />
      {/* 太阳光芒：左、左上、左下三道圆头短线 */}
      <g stroke="currentColor" strokeWidth={56} strokeLinecap="round" fill="none">
        <path d="M202 512h-80" />
        <path d="M293 293l-57-57" />
        <path d="M293 731l-57 57" />
      </g>
    </svg>
  );
}

// antd Icon 的 props 与原生 SVGProps 在 rotate 等属性上类型不同，按 Icon 的 props 收窄。
export const SunMoonOutlined = (props: ComponentProps<typeof Icon>) => (
  <Icon component={SunMoonSvg} {...props} />
);
