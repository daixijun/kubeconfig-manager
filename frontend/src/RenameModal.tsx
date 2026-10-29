import { useEffect } from "react";
import { App as AntApp, Form, Input, Modal } from "antd";
import { RenameContext } from "../bindings/github.com/daixijun/kubeconfig-manager/kubeconfigservice";
import { errText } from "./utils";

interface Props {
  open: boolean;
  name: string | null;
  existing: string[];
  onClose: () => void;
  onRenamed: () => void;
}

export default function RenameModal({ open, name, existing, onClose, onRenamed }: Props) {
  const { message } = AntApp.useApp();
  const [form] = Form.useForm<{ newName: string }>();

  useEffect(() => {
    if (open && name) {
      form.setFieldsValue({ newName: name });
    }
  }, [open, name, form]);

  const handleOk = async () => {
    if (!name) {
      return;
    }
    const { newName } = await form.validateFields();
    if (newName === name) {
      onRenamed();
      return;
    }
    try {
      await RenameContext(name, newName);
      message.success(`已重命名：${name} → ${newName}`);
      onRenamed();
    } catch (e) {
      message.error(errText(e));
    }
  };

  return (
    <Modal
      title="重命名 context"
      open={open}
      onCancel={onClose}
      okText="确定"
      cancelText="取消"
      onOk={() => void handleOk()}
      destroyOnHidden
    >
      <Form form={form} layout="vertical" style={{ marginTop: 8 }}>
        <Form.Item label="新名称" name="newName" initialValue={name ?? ""}>
          <Input placeholder="输入新的 context 名称" autoFocus />
        </Form.Item>
      </Form>
    </Modal>
  );
}
