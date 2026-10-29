import { useEffect, useState } from "react";
import { App as AntApp, Drawer, Spin, Typography } from "antd";
import { ReadRaw } from "../bindings/github.com/daixijun/kubeconfig-manager/kubeconfigservice";
import { errText } from "./utils";

interface Props {
  open: boolean;
  onClose: () => void;
}

export default function RawDrawer({ open, onClose }: Props) {
  const { message } = AntApp.useApp();
  const [raw, setRaw] = useState<string | null>(null);

  useEffect(() => {
    if (open) {
      setRaw(null);
      ReadRaw()
        .then(setRaw)
        .catch((e) => {
          message.error(errText(e));
          setRaw("");
        });
    }
  }, [open, message]);

  return (
    <Drawer
      title="kubeconfig 原文（只读）"
      placement="right"
      size={560}
      open={open}
      onClose={onClose}
      destroyOnHidden
      extra={
        raw !== null && raw !== "" ? (
          <Typography.Link copyable={{ text: raw }}>复制全文</Typography.Link>
        ) : null
      }
    >
      {raw === null ? (
        <div style={{ padding: "64px 0", textAlign: "center" }}>
          <Spin />
        </div>
      ) : (
        <pre className="raw-pre">{raw || "（文件为空或不存在）"}</pre>
      )}
    </Drawer>
  );
}
