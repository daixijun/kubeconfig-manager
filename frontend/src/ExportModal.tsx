import { useEffect, useState } from "react";
import { Alert, App as AntApp, Button, Modal, Space, Typography } from "antd";
import { FolderOpenOutlined } from "@ant-design/icons";
import {
  ExportContexts,
  RevealPath,
} from "../bindings/github.com/daixijun/kubeconfig-manager/kubeconfigservice";
import { errText } from "./utils";

interface Props {
  open: boolean;
  names: string[];
  onClose: () => void;
}

export default function ExportModal({ open, names, onClose }: Props) {
  const { message } = AntApp.useApp();
  const [busy, setBusy] = useState(false);
  const [path, setPath] = useState<string | null>(null);

  useEffect(() => {
    if (open) {
      setPath(null);
    }
  }, [open, names]);

  const handleExport = async () => {
    setBusy(true);
    try {
      const written = await ExportContexts(names);
      if (!written) {
        // User closed the native save dialog without choosing a location.
        message.info("已取消导出");
        return;
      }
      setPath(written);
    } catch (e) {
      message.error(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const defaultName =
    names.length === 1 ? `${names[0]}-kubeconfig.yaml` : "kubeconfig-export-<时间戳>.yaml";

  return (
    <Modal
      title="导出 kubeconfig"
      open={open}
      onCancel={onClose}
      footer={
        path ? (
          <Space>
            <Button icon={<FolderOpenOutlined />} onClick={() => void RevealPath(path)}>
              打开所在文件夹
            </Button>
            <Button type="primary" onClick={onClose}>
              完成
            </Button>
          </Space>
        ) : (
          <Space>
            <Button onClick={onClose}>取消</Button>
            <Button type="primary" loading={busy} onClick={() => void handleExport()}>
              选择保存位置…
            </Button>
          </Space>
        )
      }
    >
      {path ? (
        <Alert
          type="success"
          showIcon
          title="导出成功"
          description={
            <Typography.Paragraph copyable={{ text: path }} style={{ marginBottom: 0 }}>
              {path}
            </Typography.Paragraph>
          }
        />
      ) : (
        <Space orientation="vertical" size={8} style={{ display: "flex" }}>
          <span>
            将导出 <b>{names.length}</b> 个 context：
          </span>
          <ul style={{ margin: 0, paddingLeft: 20, maxHeight: 180, overflow: "auto" }}>
            {names.map((n) => (
              <li key={n}>{n}</li>
            ))}
          </ul>
          <Typography.Text type="secondary">
            点击「选择保存位置」后打开系统保存对话框，可自由选择目录并修改文件名（默认{" "}
            <Typography.Text code>{defaultName}</Typography.Text>
            ），导出的文件凭证数据完整保留，可直接作为独立的 kubeconfig 使用。
          </Typography.Text>
        </Space>
      )}
    </Modal>
  );
}
