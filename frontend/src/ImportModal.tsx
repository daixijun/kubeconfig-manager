import { useState } from "react";
import { Alert, App as AntApp, Button, Input, Modal, Radio, Space, Typography, Upload } from "antd";
import type { UploadFile } from "antd";
import { InboxOutlined } from "@ant-design/icons";
import { Import as ImportKubeconfig } from "../bindings/github.com/daixijun/kubeconfig-manager/kubeconfigservice";
import { ConflictPolicy } from "../bindings/github.com/daixijun/kubeconfig-manager/internal/kube/models";
import type { ImportResult } from "../bindings/github.com/daixijun/kubeconfig-manager/internal/kube/models";
import { errText } from "./utils";

const join = (list: string[] | null | undefined) => (list ?? []).join("、");

interface Props {
  open: boolean;
  onClose: () => void;
  onImported: () => void;
}

export default function ImportModal({ open, onClose, onImported }: Props) {
  const { message } = AntApp.useApp();
  const [policy, setPolicy] = useState<ConflictPolicy>(ConflictPolicy.ConflictRename);
  const [fileList, setFileList] = useState<UploadFile[]>([]);
  const [fileText, setFileText] = useState("");
  const [pasted, setPasted] = useState("");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<ImportResult | null>(null);

  const reset = () => {
    setFileList([]);
    setFileText("");
    setPasted("");
    setResult(null);
    setBusy(false);
  };

  const close = () => {
    reset();
    onClose();
  };

  const handleOk = async () => {
    const content = (fileText || pasted).trim();
    if (!content) {
      message.warning("请选择文件或粘贴 kubeconfig 内容");
      return;
    }
    setBusy(true);
    try {
      const res = await ImportKubeconfig(content, policy);
      setResult(res ?? { added: [], renamed: [], overwritten: [], unchanged: [] });
      onImported();
    } catch (e) {
      message.error(errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title="导入 kubeconfig"
      open={open}
      onCancel={close}
      width={640}
      footer={
        result ? (
          <Space>
            <Button onClick={reset}>继续导入</Button>
            <Button type="primary" onClick={close}>
              完成
            </Button>
          </Space>
        ) : (
          <Space>
            <Button onClick={close}>取消</Button>
            <Button type="primary" loading={busy} onClick={() => void handleOk()}>
              导入
            </Button>
          </Space>
        )
      }
    >
      {result ? (
        <Alert
          type="success"
          showIcon
          title="导入完成"
          description={
            <Space orientation="vertical" size={2} style={{ display: "flex" }}>
              <span>新增（{result.added?.length ?? 0} 个）：{join(result.added) || "无"}</span>
              {!!result.renamed?.length && <span>重命名：{join(result.renamed)}</span>}
              {!!result.overwritten?.length && <span>覆盖同名：{join(result.overwritten)}</span>}
              {!!result.unchanged?.length && (
                <span>内容相同已跳过：{join(result.unchanged)}</span>
              )}
            </Space>
          }
        />
      ) : (
        <Space orientation="vertical" size={16} style={{ display: "flex" }}>
          <Upload.Dragger
            accept=".yaml,.yml,.txt"
            maxCount={1}
            fileList={fileList}
            beforeUpload={async (file) => {
              setFileText(await file.text());
              setFileList([{ uid: "imported", name: file.name, status: "done" }]);
              return false;
            }}
            onRemove={() => {
              setFileText("");
              setFileList([]);
            }}
          >
            <p className="ant-upload-drag-icon">
              <InboxOutlined />
            </p>
            <p className="ant-upload-text">点击或拖拽 kubeconfig 文件到此处</p>
            <p className="ant-upload-hint">支持 .yaml / .yml 文件，读取后合并进当前配置</p>
          </Upload.Dragger>

          <Typography.Text type="secondary">或直接粘贴内容：</Typography.Text>
          <Input.TextArea
            rows={6}
            value={pasted}
            onChange={(e) => setPasted(e.target.value)}
            placeholder="apiVersion: v1&#10;kind: Config&#10;clusters: ..."
            spellCheck={false}
            disabled={!!fileText}
          />

          <div>
            <Typography.Text strong>重名冲突处理：</Typography.Text>
            <Radio.Group
              value={policy}
              onChange={(e) => setPolicy(e.target.value)}
              style={{ display: "flex", flexDirection: "column", gap: 6, marginTop: 8 }}
            >
              <Radio value={ConflictPolicy.ConflictRename}>
                自动重命名（保留原有条目，新条目加后缀，如 ctx-a → ctx-a-1）
              </Radio>
              <Radio value={ConflictPolicy.ConflictOverwrite}>覆盖同名条目</Radio>
            </Radio.Group>
          </div>
        </Space>
      )}
    </Modal>
  );
}
