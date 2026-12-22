#!/bin/sh
# 为 macOS 应用包做 ad-hoc 签名。mygo.json 的 macos.signCommand 会调用它，
# %1 是应用包路径；mygo build 在应用包内容齐全之后、写更新归档和磁盘映像
# 之前运行它，所以更新里的应用和 DMG 里的都是签过名的。
#
# 为什么要自己签：codesign 只存在于 macOS，而 CI 跑在 Ubuntu 上（macOS
# runner 经常排队到超时）。未签名的应用包其他 Mac 打不开，更新上去之后
# 应用就起不来了。
#
# ad-hoc 签名只保证应用包自洽、能在本机打开；它不带 Apple 的身份，
# 从浏览器下载的副本仍会被 Gatekeeper 拦下（右键「打开」或
# `xattr -cr <应用>` 放行）。要消除这个提示需要 Apple Developer Program
# 的 Developer ID 证书：那时在下面的分支里改用
#   rcodesign sign --p12-file "$MACOS_CERTIFICATE_FILE" \
#     --p12-password "$MACOS_CERTIFICATE_PASSWORD" --code-signature-flags runtime "$app"
# 并用 rcodesign notary-submit 公证，同样不需要 macOS。
set -eu

app="$1"

case "$(uname -s)" in
  Darwin)
    # 本地构建：沿用系统自带的 codesign，磁盘映像也照常生成。
    exec codesign --force --sign - "$app"
    ;;
  *)
    # CI（Linux）：rcodesign 不带证书时就是 ad-hoc 签名，它会签整个应用包。
    exec rcodesign sign "$app"
    ;;
esac
