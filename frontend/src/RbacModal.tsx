import { useCallback, useEffect, useState } from "react";
import {
  Alert,
  App as AntApp,
  AutoComplete,
  Button,
  Collapse,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Radio,
  Select,
  Space,
  Spin,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  Upload,
} from "antd";
import type { ColumnsType } from "antd/es/table";
import {
  ApiOutlined,
  DeleteOutlined,
  FolderOpenOutlined,
  PlusOutlined,
  UploadOutlined,
} from "@ant-design/icons";
import {
  Import as ImportKubeconfig,
  RbacCreateUser,
  RbacDeleteUser,
  RbacListNamespaces,
  RbacListRoles,
  RbacListUsers,
  RbacTestConnection,
  SaveKubeconfigFile,
} from "../bindings/github.com/daixijun/kubeconfig-manager/kubeconfigservice";
import { ConflictPolicy } from "../bindings/github.com/daixijun/kubeconfig-manager/internal/kube/models";
import type { ContextInfo } from "../bindings/github.com/daixijun/kubeconfig-manager/internal/kube/models";
import type {
  BoundRole,
  CreateResult,
  PolicyRule,
  RoleNames,
  UserSummary,
} from "../bindings/github.com/daixijun/kubeconfig-manager/internal/rbac/models";
import { errText } from "./utils";

const DAY_SECONDS = 86400;
const YEAR_SECONDS = 365 * DAY_SECONDS;

const BUILTIN_ROLE_OPTIONS = [
  { value: "view", label: "view — 只读，可查看大部分资源" },
  { value: "edit", label: "edit — 读写命名空间内资源（不含 RBAC）" },
  { value: "admin", label: "admin — 命名空间管理员（可管理 RBAC）" },
  { value: "cluster-admin", label: "cluster-admin — 集群超级管理员（慎选）" },
];

const EXPIRY_PRESETS: Record<string, number> = {
  "30d": 30 * DAY_SECONDS,
  "1y": YEAR_SECONDS,
  "10y": 10 * YEAR_SECONDS,
};

// Select 的 value 不能用空串展示，"core" 在提交时映射回核心 API 组（""）。
const API_GROUP_OPTIONS = [
  { value: "core", label: "core（核心 API 组：pods/services 等）" },
  { value: "apps", label: "apps（deployments 等）" },
  { value: "batch", label: "batch（jobs/cronjobs）" },
  { value: "networking.k8s.io", label: "networking.k8s.io（ingresses 等）" },
  { value: "rbac.authorization.k8s.io", label: "rbac.authorization.k8s.io（roles 等）" },
  { value: "storage.k8s.io", label: "storage.k8s.io（storageclasses 等）" },
  { value: "policy", label: "policy（poddisruptionbudgets）" },
  { value: "*", label: "*（全部 API 组）" },
];

const RESOURCE_OPTIONS = [
  "pods",
  "deployments",
  "statefulsets",
  "daemonsets",
  "replicasets",
  "services",
  "endpoints",
  "configmaps",
  "secrets",
  "persistentvolumeclaims",
  "ingresses",
  "networkpolicies",
  "jobs",
  "cronjobs",
  "horizontalpodautoscalers",
  "serviceaccounts",
  "roles",
  "rolebindings",
  "namespaces",
  "nodes",
  "persistentvolumes",
  "storageclasses",
  "*",
].map((r) => ({ value: r, label: r === "*" ? "*（全部资源）" : r }));

const VERB_OPTIONS = [
  { value: "get", label: "get" },
  { value: "list", label: "list" },
  { value: "watch", label: "watch" },
  { value: "create", label: "create" },
  { value: "update", label: "update" },
  { value: "patch", label: "patch" },
  { value: "delete", label: "delete" },
  { value: "deletecollection", label: "deletecollection" },
  { value: "*", label: "*（全部操作）" },
];

const SA_NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/;

interface CreateFormValues {
  credentialType: string;
  username: string;
  expiry: string;
  customExpiryDays: number | null;
  scope: string;
  roleMode: string;
  builtinRole?: string;
  existingRole?: string;
  customRoleName?: string;
  rules?: PolicyRule[];
}

interface Props {
  open: boolean;
  onClose: () => void;
  contexts: ContextInfo[];
  defaultContext: string | null;
}

export default function RbacModal({ open, onClose, contexts, defaultContext }: Props) {
  const { message } = AntApp.useApp();
  const [form] = Form.useForm<CreateFormValues>();
  const [activeTab, setActiveTab] = useState("create");
  const [contextName, setContextName] = useState<string | null>(defaultContext);
  const [namespace, setNamespace] = useState("default");
  const [nsOptions, setNsOptions] = useState<string[]>(["default"]);
  const [testing, setTesting] = useState(false);
  const [serverVersion, setServerVersion] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<CreateResult | null>(null);
  const [caCert, setCaCert] = useState("");
  const [caCertName, setCaCertName] = useState("");
  const [caKey, setCaKey] = useState("");
  const [caKeyName, setCaKeyName] = useState("");
  const [roleNames, setRoleNames] = useState<RoleNames | null>(null);

  const credentialType = Form.useWatch("credentialType", form) ?? "serviceaccount";
  const roleMode = Form.useWatch("roleMode", form) ?? "builtin";
  const expiry = Form.useWatch("expiry", form) ?? "1y";

  useEffect(() => {
    if (open) {
      setActiveTab("create");
      setContextName(defaultContext);
      setNamespace("default");
      setServerVersion(null);
      setResult(null);
      setCaCert("");
      setCaCertName("");
      setCaKey("");
      setCaKeyName("");
      setRoleNames(null);
      form.resetFields();
    }
  }, [open, defaultContext, form]);

  // Cluster-reachable metadata follows the selected context/namespace;
  // failures keep the defaults and surface when the user tests the connection.
  useEffect(() => {
    if (!open || !contextName) {
      return;
    }
    setServerVersion(null);
    RbacListNamespaces(contextName)
      .then((list) => setNsOptions(list?.length ? list : ["default"]))
      .catch(() => setNsOptions(["default"]));
    RbacListRoles(contextName, namespace)
      .then(setRoleNames)
      .catch(() => setRoleNames(null));
  }, [open, contextName, namespace]);

  const handleTest = async () => {
    if (!contextName) {
      return;
    }
    setTesting(true);
    try {
      const version = await RbacTestConnection(contextName);
      setServerVersion(version);
      message.success(`连接成功：${version}`);
    } catch (e) {
      setServerVersion(null);
      message.error(errText(e));
    } finally {
      setTesting(false);
    }
  };

  const resetResult = () => {
    setResult(null);
    form.resetFields();
  };

  const handleCreate = async () => {
    if (!contextName) {
      message.warning("请先选择集群");
      return;
    }
    const values = await form.validateFields();
    if (values.credentialType === "certificate" && (!caCert || !caKey)) {
      message.warning("客户端证书方式需要提供集群 CA 证书与 CA 私钥");
      return;
    }
    let expirySeconds: number;
    if (values.expiry === "0") {
      expirySeconds = 0;
    } else if (values.expiry === "custom") {
      expirySeconds = Math.round((values.customExpiryDays ?? 0) * DAY_SECONDS);
    } else {
      expirySeconds = EXPIRY_PRESETS[values.expiry] ?? YEAR_SECONDS;
    }
    if (values.credentialType === "certificate" && expirySeconds === 0) {
      expirySeconds = YEAR_SECONDS; // 证书不支持永不过期，兜底 1 年
    }
    const roleName =
      values.roleMode === "builtin"
        ? values.builtinRole
        : values.roleMode === "existing"
          ? values.existingRole
          : values.customRoleName;

    setBusy(true);
    try {
      const res = await RbacCreateUser({
        contextName,
        namespace,
        username: values.username.trim(),
        credentialType: values.credentialType,
        scope: values.scope,
        roleMode: values.roleMode,
        roleName: roleName ?? "",
        customRules:
          values.roleMode === "custom"
            ? (values.rules ?? []).map((r) => ({
                apiGroups: (r.apiGroups ?? []).map((g) => (g === "core" ? "" : g)),
                resources: r.resources ?? [],
                resourceNames: r.resourceNames ?? [],
                verbs: r.verbs ?? [],
              }))
            : [],
        expirySeconds,
        groups: [],
        caCertPem: caCert,
        caKeyPem: caKey,
        newContextName: "",
      });
      setResult(res ?? null);
    } catch (e) {
      message.error(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const handleSaveFile = async () => {
    if (!result) {
      return;
    }
    setBusy(true);
    try {
      const path = await SaveKubeconfigFile(result.kubeconfig, `${result.contextName}-kubeconfig.yaml`);
      if (!path) {
        message.info("已取消保存");
        return;
      }
      message.success(`已保存到 ${path}`);
    } catch (e) {
      message.error(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const handleImport = async () => {
    if (!result) {
      return;
    }
    setBusy(true);
    try {
      const res = await ImportKubeconfig(result.kubeconfig, ConflictPolicy.ConflictRename);
      message.success(`已导入到当前管理的 kubeconfig（新增 ${res?.added?.length ?? 0} 个 context）`);
    } catch (e) {
      message.error(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const expiryOptions = [
    ...(credentialType === "serviceaccount"
      ? [{ value: "0", label: "永不过期（长期 Secret 令牌）" }]
      : []),
    { value: "30d", label: "30 天" },
    { value: "1y", label: "1 年" },
    { value: "10y", label: "10 年" },
    { value: "custom", label: "自定义（天）…" },
  ];

  const resultView = result ? (
    <Space orientation="vertical" size={12} style={{ display: "flex" }}>
      <Alert
        type="success"
        showIcon
        title="用户已创建并完成授权"
        description={
          <div>
            <ul style={{ margin: "4px 0 8px", paddingLeft: 20 }}>
              {(result.created ?? []).map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
            <div>
              凭证有效期：
              {result.expiresAt ? (
                <Typography.Text code>{result.expiresAt.replace("T", " ").slice(0, 16)}</Typography.Text>
              ) : (
                <Tag color="green">永不过期</Tag>
              )}
            </div>
            <div>
              新 context 名称：<Typography.Text code>{result.contextName}</Typography.Text>
            </div>
          </div>
        }
      />
      <Collapse
        ghost
        items={[
          {
            key: "yaml",
            label: (
              <Typography.Text copyable={{ text: result.kubeconfig, tooltips: ["复制 kubeconfig", "已复制"] }}>
                查看 / 复制 kubeconfig 内容
              </Typography.Text>
            ),
            children: (
              <pre className="raw-pre" style={{ maxHeight: 260 }}>
                {result.kubeconfig}
              </pre>
            ),
          },
        ]}
      />
      <Typography.Text type="secondary">
        「保存为文件」导出独立 kubeconfig；「导入到当前配置」把它并入本应用管理的配置列表，稍后可在表格中切换。
      </Typography.Text>
    </Space>
  ) : null;

  const createForm = (
    <Form
      form={form}
      layout="vertical"
      initialValues={{
        credentialType: "serviceaccount",
        username: "",
        expiry: "1y",
        customExpiryDays: 365,
        scope: "namespace",
        roleMode: "builtin",
        builtinRole: "view",
        rules: [{ apiGroups: ["core"], resources: ["pods"], verbs: ["get", "list"], resourceNames: [] }],
      }}
    >
      <Form.Item label="凭证方式" name="credentialType" style={{ marginBottom: 12 }}>
        <Radio.Group
          optionType="button"
          buttonStyle="solid"
          onChange={(e) => {
            if (e.target.value === "certificate" && form.getFieldValue("expiry") === "0") {
              form.setFieldValue("expiry", "1y");
            }
          }}
        >
          <Radio.Button value="serviceaccount">ServiceAccount 令牌</Radio.Button>
          <Radio.Button value="certificate">客户端证书</Radio.Button>
        </Radio.Group>
      </Form.Item>

      <Form.Item
        label={credentialType === "serviceaccount" ? "用户名（ServiceAccount 名称）" : "用户名（证书 CN）"}
        name="username"
        style={{ marginBottom: 12 }}
        rules={[
          { required: true, message: "请输入用户名" },
          {
            validator: (_rule, value: string) => {
              if (!value || credentialType !== "serviceaccount") {
                return Promise.resolve();
              }
              return SA_NAME_PATTERN.test(value) && value.length <= 63
                ? Promise.resolve()
                : Promise.reject(new Error("仅允许小写字母、数字与中划线，以字母或数字开头和结尾（最长 63）"));
            },
          },
        ]}
      >
        <Input placeholder={credentialType === "serviceaccount" ? "如 dev-user" : "如 bob@example.com"} />
      </Form.Item>

      {credentialType === "certificate" && (
        <Form.Item label="集群 CA 证书与私钥（用于签发用户证书，仅在本机内存中使用）" required style={{ marginBottom: 12 }}>
          <Space wrap>
            <Upload
              accept=".pem,.crt,.cer,.key,.txt"
              maxCount={1}
              showUploadList={false}
              beforeUpload={(file) => {
                void file.text().then((text) => {
                  setCaCert(text);
                  setCaCertName(file.name);
                });
                return false;
              }}
            >
              <Button icon={<UploadOutlined />}>
                {caCertName ? `CA 证书：${caCertName}` : "选择 CA 证书"}
              </Button>
            </Upload>
            <Upload
              accept=".pem,.key,.txt"
              maxCount={1}
              showUploadList={false}
              beforeUpload={(file) => {
                void file.text().then((text) => {
                  setCaKey(text);
                  setCaKeyName(file.name);
                });
                return false;
              }}
            >
              <Button icon={<UploadOutlined />}>
                {caKeyName ? `CA 私钥：${caKeyName}` : "选择 CA 私钥"}
              </Button>
            </Upload>
          </Space>
        </Form.Item>
      )}

      <Space size="large" wrap style={{ marginBottom: 12 }}>
        <Form.Item label="凭证有效期" name="expiry" style={{ marginBottom: 0 }}>
          <Select style={{ width: 220 }} options={expiryOptions} />
        </Form.Item>
        {credentialType === "certificate" && (
          <Typography.Text type="secondary" style={{ alignSelf: "flex-end", paddingBottom: 8 }}>
            证书有效期不会超过 CA 自身有效期
          </Typography.Text>
        )}
      </Space>

      {expiry === "custom" && (
        <Form.Item
          label="自定义有效期（天）"
          name="customExpiryDays"
          style={{ marginBottom: 12 }}
          rules={[
            { required: true, message: "请输入天数" },
            {
              validator: (_rule, value: number) =>
                value >= 1 ? Promise.resolve() : Promise.reject(new Error("至少 1 天")),
            },
          ]}
        >
          <InputNumber min={1} max={36500} style={{ width: 160 }} />
        </Form.Item>
      )}

      <Form.Item label="授权范围" name="scope" style={{ marginBottom: 12 }}>
        <Radio.Group
          options={[
            { value: "namespace", label: "命名空间内（RoleBinding）" },
            { value: "cluster", label: "集群级 · 所有命名空间（ClusterRoleBinding）" },
          ]}
        />
      </Form.Item>

      <Form.Item label="角色来源" name="roleMode" style={{ marginBottom: 12 }}>
        <Radio.Group
          options={[
            { value: "builtin", label: "内置角色" },
            { value: "existing", label: "已有角色" },
            { value: "custom", label: "自定义角色" },
          ]}
          optionType="button"
        />
      </Form.Item>

      {roleMode === "builtin" && (
        <Form.Item
          label="内置角色"
          name="builtinRole"
          style={{ marginBottom: 12 }}
          rules={[{ required: true, message: "请选择内置角色" }]}
        >
          <Select style={{ maxWidth: 420 }} options={BUILTIN_ROLE_OPTIONS} />
        </Form.Item>
      )}

      {roleMode === "existing" && (
        <Form.Item
          label="已有角色（命名空间角色与集群角色均可绑定）"
          name="existingRole"
          style={{ marginBottom: 12 }}
          rules={[{ required: true, message: "请选择已有角色" }]}
        >
          <Select
            style={{ maxWidth: 420 }}
            showSearch
            placeholder={roleNames ? "搜索或选择角色" : "正在加载角色列表…"}
            options={[
              {
                label: "命名空间角色（Role）",
                options: (roleNames?.roles ?? []).map((r) => ({ value: r, label: r })),
              },
              {
                label: "集群角色（ClusterRole）",
                options: (roleNames?.clusterRoles ?? []).map((r) => ({ value: r, label: r })),
              },
            ]}
          />
        </Form.Item>
      )}

      {roleMode === "custom" && (
        <>
          <Form.Item
            label="自定义角色名称"
            name="customRoleName"
            style={{ marginBottom: 12 }}
            rules={[
              { required: true, message: "请输入角色名称" },
              {
                pattern: /^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$/,
                message: "仅允许小写字母、数字、中划线与点，以字母或数字开头和结尾",
              },
            ]}
          >
            <Input placeholder="如 pod-reader" style={{ maxWidth: 280 }} />
          </Form.Item>
          <Form.Item label="权限规则" required style={{ marginBottom: 0 }}>
            <Form.List name="rules">
              {(fields, { add, remove }) => (
                <Space orientation="vertical" size={8} style={{ display: "flex" }}>
                  {fields.map(({ key, name }) => (
                    <Space key={key} align="start" style={{ display: "flex" }}>
                      <Form.Item
                        name={[name, "apiGroups"]}
                        rules={[{ required: true, message: "选择 API 组" }]}
                        style={{ marginBottom: 0 }}
                      >
                        <Select mode="tags" style={{ width: 220 }} options={API_GROUP_OPTIONS} placeholder="API 组" />
                      </Form.Item>
                      <Form.Item
                        name={[name, "resources"]}
                        rules={[{ required: true, message: "选择资源" }]}
                        style={{ marginBottom: 0 }}
                      >
                        <Select mode="tags" style={{ width: 220 }} options={RESOURCE_OPTIONS} placeholder="资源" />
                      </Form.Item>
                      <Form.Item
                        name={[name, "verbs"]}
                        rules={[{ required: true, message: "选择操作" }]}
                        style={{ marginBottom: 0 }}
                      >
                        <Select mode="tags" style={{ width: 220 }} options={VERB_OPTIONS} placeholder="操作" />
                      </Form.Item>
                      <Form.Item style={{ marginBottom: 0 }}>
                        {fields.length > 1 && (
                          <Button type="text" danger icon={<DeleteOutlined />} onClick={() => remove(name)} />
                        )}
                      </Form.Item>
                    </Space>
                  ))}
                  <Button
                    type="dashed"
                    icon={<PlusOutlined />}
                    onClick={() => add({ apiGroups: ["core"], resources: [], verbs: [], resourceNames: [] })}
                  >
                    添加规则
                  </Button>
                </Space>
              )}
            </Form.List>
          </Form.Item>
        </>
      )}
    </Form>
  );

  return (
    <Modal
      title={
        <Space>
          <ApiOutlined />
          用户授权（RBAC）
        </Space>
      }
      open={open}
      onCancel={onClose}
      width={780}
      styles={{ body: { paddingTop: 16, maxHeight: "72vh", overflowY: "auto" } }}
      footer={
        result ? (
          <Space>
            <Button icon={<FolderOpenOutlined />} loading={busy} onClick={() => void handleSaveFile()}>
              保存为文件
            </Button>
            <Button type="primary" ghost loading={busy} onClick={() => void handleImport()}>
              导入到当前配置
            </Button>
            <Button onClick={resetResult}>继续创建</Button>
            <Button type="primary" onClick={onClose}>
              完成
            </Button>
          </Space>
        ) : (
          <Space>
            <Button onClick={onClose}>取消</Button>
            <Button type="primary" loading={busy} onClick={() => void handleCreate()}>
              创建并生成 kubeconfig
            </Button>
          </Space>
        )
      }
    >
      {result ? (
        resultView
      ) : (
        <>
          <Space orientation="vertical" size={4} style={{ display: "flex", marginBottom: 16 }}>
            <Space wrap>
              <span>集群（context）：</span>
              <Select
                style={{ width: 260 }}
                placeholder="选择集群"
                value={contextName}
                onChange={setContextName}
                options={contexts.map((c) => ({
                  value: c.name,
                  label: c.current ? `${c.name}（当前）` : c.name,
                }))}
              />
              <Button loading={testing} disabled={!contextName} onClick={() => void handleTest()}>
                测试连接
              </Button>
              {serverVersion && <Tag color="green">{serverVersion}</Tag>}
            </Space>
            <Space wrap>
              <span>命名空间：</span>
              <AutoComplete
                style={{ width: 260 }}
                value={namespace}
                onChange={setNamespace}
                options={nsOptions.map((n) => ({ value: n }))}
                placeholder="命名空间（可手动输入）"
              />
            </Space>
          </Space>
          <Tabs
            activeKey={activeTab}
            onChange={setActiveTab}
            items={[
              { key: "create", label: "创建用户", children: createForm },
              {
                key: "users",
                label: "已有用户",
                children: <UsersPanel contextName={contextName} namespace={namespace} />,
              },
            ]}
          />
        </>
      )}
    </Modal>
  );
}

function UsersPanel({ contextName, namespace }: { contextName: string | null; namespace: string }) {
  const { message } = AntApp.useApp();
  const [users, setUsers] = useState<UserSummary[]>([]);
  const [loading, setLoading] = useState(false);
  const [deleting, setDeleting] = useState<string | null>(null);

  const load = useCallback(async () => {
    if (!contextName) {
      setUsers([]);
      return;
    }
    setLoading(true);
    try {
      const list = await RbacListUsers(contextName, namespace);
      setUsers(list ?? []);
    } catch (e) {
      setUsers([]);
      message.error(errText(e));
    } finally {
      setLoading(false);
    }
  }, [contextName, namespace, message]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleDelete = async (user: UserSummary) => {
    if (!contextName) {
      return;
    }
    setDeleting(`${user.kind}/${user.name}`);
    try {
      await RbacDeleteUser(contextName, namespace, user.name, user.kind);
      message.success(`已删除用户 ${user.name} 及其授权绑定`);
      await load();
    } catch (e) {
      message.error(errText(e));
    } finally {
      setDeleting(null);
    }
  };

  const columns: ColumnsType<UserSummary> = [
    {
      title: "名称",
      dataIndex: "name",
      width: 200,
      render: (name: string) => <Typography.Text strong>{name}</Typography.Text>,
    },
    {
      title: "类型",
      dataIndex: "kind",
      width: 130,
      render: (kind: string) =>
        kind === "ServiceAccount" ? (
          <Tag color="blue">ServiceAccount</Tag>
        ) : (
          <Tooltip title="由客户端证书等外部凭证认证的用户">
            <Tag color="orange">证书用户</Tag>
          </Tooltip>
        ),
    },
    {
      title: "绑定角色",
      dataIndex: "roles",
      render: (_: unknown, record: UserSummary) => {
        const roles = record.roles ?? [];
        if (roles.length === 0) {
          return <Typography.Text type="secondary">-</Typography.Text>;
        }
        return (
          <Space size={4} wrap>
            {roles.map((r: BoundRole) => (
              <Tooltip
                key={`${r.scope}/${r.binding}`}
                title={`${r.kind} · ${r.scope === "cluster" ? "集群级" : "命名空间内"} · 绑定名 ${r.binding}`}
              >
                <Tag color={r.scope === "cluster" ? "purple" : "cyan"}>{r.role}</Tag>
              </Tooltip>
            ))}
          </Space>
        );
      },
    },
    {
      title: "创建时间",
      dataIndex: "creationTime",
      width: 150,
      render: (t: string) => t || "-",
    },
    {
      title: "操作",
      key: "actions",
      width: 90,
      render: (_: unknown, record: UserSummary) => {
        const isDefaultSA = record.kind === "ServiceAccount" && record.name === "default";
        return (
          <Popconfirm
            title={record.kind === "ServiceAccount" ? `删除 ${record.name} 及其授权？` : `解除 ${record.name} 的全部授权？`}
            description={
              record.kind === "ServiceAccount"
                ? "将同时删除该 ServiceAccount、其令牌 Secret 与全部角色绑定"
                : "证书本身无法吊销，仅删除其全部角色绑定以撤销权限"
            }
            okText="删除"
            okButtonProps={{ danger: true }}
            disabled={isDefaultSA}
            onConfirm={() => void handleDelete(record)}
          >
            <Button
              type="text"
              size="small"
              danger
              icon={<DeleteOutlined />}
              loading={deleting === `${record.kind}/${record.name}`}
              disabled={isDefaultSA}
            />
          </Popconfirm>
        );
      },
    },
  ];

  return (
    <Spin spinning={loading}>
      <Table
        size="small"
        rowKey={(r) => `${r.kind}/${r.name}`}
        columns={columns}
        dataSource={users}
        pagination={false}
        locale={{ emptyText: "该命名空间下暂无用户" }}
        style={{ paddingBottom: 8 }}
      />
    </Spin>
  );
}
