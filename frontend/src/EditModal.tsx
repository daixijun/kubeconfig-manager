import { useEffect, useState } from "react";
import {
  Alert,
  App as AntApp,
  Form,
  Input,
  Modal,
  Space,
  Spin,
  Switch,
  Tag,
  Typography,
} from "antd";
import {
  GetContextDetail,
  UpdateContext,
} from "../bindings/github.com/daixijun/kubeconfig-manager/kubeconfigservice";
import type { ContextDetail } from "../bindings/github.com/daixijun/kubeconfig-manager/internal/kube/models";
import { errText } from "./utils";

interface Props {
  open: boolean;
  name: string | null;
  onClose: () => void;
  onSaved: () => void;
}

interface FormValues {
  server: string;
  namespace: string;
  token: string;
  username: string;
  password: string;
  clientCert: string;
  clientKey: string;
  caData: string;
  insecureSkipTlsVerify: boolean;
}

// Which credential fields the edit form offers for an auth type. Types the
// form cannot edit (exec / auth-provider) only show a note.
function credentialMode(
  authType: string
): "token" | "basic" | "cert" | "both" | "readonly" {
  switch (authType) {
    case "token":
      return "token";
    case "basic":
      return "basic";
    case "client-cert":
      return "cert";
    case "none":
      return "both";
    default:
      return "readonly";
  }
}

function ReadonlyAuthNote({ detail }: { detail: ContextDetail }) {
  let text: string;
  switch (detail.authType) {
    case "exec":
      text = detail.execCommand ? `Exec 认证：${detail.execCommand}` : "Exec 认证";
      break;
    default:
      text = `由认证插件（${detail.authType}）提供`;
  }
  return (
    <Form.Item label="凭证">
                    <Space orientation="vertical" size={2}>
        <Typography.Text type="secondary">{text}</Typography.Text>
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          该类型凭证不支持在表单中修改，如需变更请在「查看原文」中编辑
        </Typography.Text>
      </Space>
    </Form.Item>
  );
}

export default function EditModal({ open, name, onClose, onSaved }: Props) {
  const { message } = AntApp.useApp();
  const [form] = Form.useForm<FormValues>();
  const [detail, setDetail] = useState<ContextDetail | null>(null);
  const [busy, setBusy] = useState(false);

  const mode = credentialMode(detail?.authType ?? "none");
  const showToken = mode === "token" || mode === "both";
  const showBasic = mode === "basic" || mode === "both";

  // Cert and key must be filled (or cleared) together.
  const certPairRule = (other: "clientCert" | "clientKey") => ({
    validator(_: unknown, value: string) {
      const otherValue = (form.getFieldValue(other) as string) ?? "";
      const filled = (value ?? "").trim().length > 0;
      const otherFilled = otherValue.trim().length > 0;
      return filled === otherFilled
        ? Promise.resolve()
        : Promise.reject(new Error("证书与私钥需成对填写（或同时留空）"));
    },
  });

  // A CA cannot coexist with insecure-skip-tls-verify (client-go semantics).
  const caConflictRule = {
    validator(_: unknown, value: string) {
      if ((value ?? "").trim() && form.getFieldValue("insecureSkipTlsVerify")) {
        return Promise.reject(new Error("已启用「跳过 TLS 校验」，不能同时配置 CA 证书"));
      }
      return Promise.resolve();
    },
  };
  const insecureConflictRule = {
    validator(_: unknown, checked: boolean) {
      if (checked && String(form.getFieldValue("caData") ?? "").trim()) {
        return Promise.reject(new Error("已配置 CA 证书，不能同时跳过 TLS 校验"));
      }
      return Promise.resolve();
    },
  };

  useEffect(() => {
    if (open && name) {
      setDetail(null);
      form.resetFields();
      GetContextDetail(name)
        .then((d) => {
          setDetail(d);
          form.setFieldsValue({
            server: d?.server ?? "",
            namespace: d?.namespace ?? "",
            token: d?.token ?? "",
            username: d?.username ?? "",
            password: d?.password ?? "",
            clientCert: d?.clientCert ?? "",
            clientKey: d?.clientKey ?? "",
            caData: d?.certificateAuthorityData ?? "",
            insecureSkipTlsVerify: d?.insecureSkipTlsVerify ?? false,
          });
        })
        .catch((e) => message.error(errText(e)));
    }
  }, [open, name, form, message]);

  const handleOk = async () => {
    if (!name) {
      return;
    }
    const values = await form.validateFields();
    // Only submit the credential fields the form actually shows; hidden ones
    // stay null so existing values in the kubeconfig are preserved.
    // For cert credentials: contexts with inline data always send the pair
    // (empty clears); path-based ones send only when the user typed content,
    // so leaving both empty keeps the referenced files untouched. The CA
    // field follows the same rule.
    const hadInlineCert = !!(detail?.clientCert || detail?.clientKey);
    const certEntered =
      mode === "cert" && !!(values.clientCert?.trim() || values.clientKey?.trim());
    const sendCert = mode === "cert" && (hadInlineCert || certEntered);
    const sendCA = !!detail?.certificateAuthorityData || !!values.caData?.trim();
    setBusy(true);
    try {
      await UpdateContext(name, {
        server: values.server,
        namespace: values.namespace,
        insecureSkipTlsVerify: values.insecureSkipTlsVerify,
        token: showToken ? (values.token ?? "") : null,
        username: showBasic ? (values.username ?? "") : null,
        password: showBasic ? (values.password ?? "") : null,
        clientCert: sendCert ? (values.clientCert ?? "") : null,
        clientKey: sendCert ? (values.clientKey ?? "") : null,
        certificateAuthorityData: sendCA ? (values.caData ?? "") : null,
      });
      message.success(`已保存对 ${name} 的修改`);
      onSaved();
    } catch (e) {
      message.error(errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={`编辑 context：${name ?? ""}`}
      open={open}
      onCancel={onClose}
      width={560}
      okText="保存"
      cancelText="取消"
      confirmLoading={busy}
      onOk={() => void handleOk()}
      destroyOnHidden
    >
      {detail ? (
        <Form form={form} layout="vertical" style={{ marginTop: 8 }}>
          <Form.Item
            label="集群 API Server"
            name="server"
            rules={[{ required: true, message: "API Server 不能为空" }]}
          >
            <Input placeholder="https://kubernetes.default.svc:6443" />
          </Form.Item>
          <Form.Item label="Namespace" name="namespace">
            <Input placeholder="留空表示 default" />
          </Form.Item>

          <Form.Item label="凭证类型">
            <Tag>{detail.authType || "none"}</Tag>
            {mode === "both" && (
              <Typography.Text type="secondary" style={{ marginLeft: 8 }}>
                当前未配置凭证，可填写 Token 或用户名/密码
              </Typography.Text>
            )}
          </Form.Item>

          {mode === "readonly" ? (
            <ReadonlyAuthNote detail={detail} />
          ) : (
            <>
              {mode === "cert" && (
                <>
                  {detail.clientCertificate && !detail.clientCert && (
                    <Alert
                      type="info"
                      showIcon
                      style={{ marginBottom: 16 }}
                      title={`当前使用证书文件：${detail.clientCertificate}`}
                      description="在下方粘贴证书与私钥内容并保存，凭证将改为内联保存在 kubeconfig 中；两者留空则保持现有配置不变。"
                    />
                  )}
                  <Form.Item
                    label="客户端证书"
                    name="clientCert"
                    dependencies={["clientKey"]}
                    rules={[certPairRule("clientKey")]}
                    extra="PEM 文本（-----BEGIN CERTIFICATE----- 开头）或 kubeconfig 中的 base64 字符串均可"
                  >
                    <Input.TextArea
                      rows={5}
                      spellCheck={false}
                      placeholder={"-----BEGIN CERTIFICATE-----\n…"}
                    />
                  </Form.Item>
                  <Form.Item
                    label="客户端私钥"
                    name="clientKey"
                    dependencies={["clientCert"]}
                    rules={[certPairRule("clientCert")]}
                  >
                    <Input.TextArea
                      rows={5}
                      spellCheck={false}
                      placeholder={"-----BEGIN PRIVATE KEY-----\n…"}
                    />
                  </Form.Item>
                </>
              )}
              {showToken && (
                <Form.Item label="Token" name="token">
                  <Input.TextArea
                    rows={2}
                    placeholder={mode === "both" ? "填写 Bearer token（可选）" : "Bearer token"}
                    spellCheck={false}
                  />
                </Form.Item>
              )}
              {showBasic && (
                <Space size={12} style={{ display: "flex" }} align="start">
                  <Form.Item
                    label="用户名"
                    name="username"
                    style={{ flex: 1, minWidth: 200 }}
                  >
                    <Input autoComplete="off" placeholder={mode === "both" ? "可选" : ""} />
                  </Form.Item>
                  <Form.Item
                    label="密码"
                    name="password"
                    style={{ flex: 1, minWidth: 200 }}
                  >
                    <Input.Password autoComplete="new-password" />
                  </Form.Item>
                </Space>
              )}
            </>
          )}

          {detail.certificateAuthority && !detail.certificateAuthorityData && (
            <Typography.Text
              type="secondary"
              style={{ display: "block", marginBottom: 8, fontSize: 12 }}
            >
              当前使用 CA 证书文件：{detail.certificateAuthority}，留空保持不变；粘贴内容后将改为内联保存。
            </Typography.Text>
          )}
          <Form.Item
            label="CA 证书（certificate-authority）"
            name="caData"
            dependencies={["insecureSkipTlsVerify"]}
            rules={[caConflictRule]}
            extra="校验 API Server 的根证书；PEM 文本或 base64 均可，与「跳过 TLS 校验」互斥"
          >
            <Input.TextArea
              rows={4}
              spellCheck={false}
              placeholder={"-----BEGIN CERTIFICATE-----\n…"}
            />
          </Form.Item>

          <Form.Item
            label="跳过 TLS 证书校验（insecure-skip-tls-verify）"
            name="insecureSkipTlsVerify"
            valuePropName="checked"
            dependencies={["caData"]}
            rules={[insecureConflictRule]}
          >
            <Switch />
          </Form.Item>
        </Form>
      ) : (
        <div style={{ padding: "48px 0", textAlign: "center" }}>
          <Spin />
        </div>
      )}
    </Modal>
  );
}
