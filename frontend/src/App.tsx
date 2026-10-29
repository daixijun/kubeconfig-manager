import { useCallback, useEffect, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { Events } from "@wailsio/runtime";
import { KubeconfigChanged } from "../bindings/events";
import {
  App as AntApp,
  Button,
  Dropdown,
  Flex,
  Input,
  Layout,
  Space,
  Tag,
  Tooltip,
  Typography,
} from "antd";
import type { MenuProps } from "antd";
import {
  DownloadOutlined,
  FileTextOutlined,
  MoonOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  SearchOutlined,
  SunOutlined,
  UploadOutlined,
} from "@ant-design/icons";
import {
  ContextKubeconfig,
  GetConfigPath,
  ListContexts,
  SwitchContext,
  DeleteContext,
} from "../bindings/github.com/daixijun/kubeconfig-manager/kubeconfigservice";
import type { ContextInfo } from "../bindings/github.com/daixijun/kubeconfig-manager/internal/kube/models";
import { errText, copyText } from "./utils";
import { useTheme } from "./theme";
import type { ThemeMode } from "./theme";
import { SunMoonOutlined } from "./icons";
import ContextTable from "./ContextTable";
import ImportModal from "./ImportModal";
import EditModal from "./EditModal";
import RenameModal from "./RenameModal";
import ExportModal from "./ExportModal";
import RawDrawer from "./RawDrawer";
import RbacModal from "./RbacModal";

const { Header, Content } = Layout;

// 图标语义：浅色=太阳，深色=月亮，跟随系统=日+月结合的单体图标
const THEME_META: Record<ThemeMode, { icon: ReactNode; label: string }> = {
  system: { icon: <SunMoonOutlined />, label: "跟随系统" },
  light: { icon: <SunOutlined />, label: "浅色" },
  dark: { icon: <MoonOutlined />, label: "深色" },
};

// 顶部展示用的路径缩短：home 目录折叠为 ~，超长时中段省略（保留首尾）。
// 不用 Typography ellipsis——它在 flex 头部里测量坍缩时会把整段文字缩成一个「…」
const HOME_PREFIX_RE = /^\/(?:Users|home)\/[^/]+/;

function shortenPath(path: string, max = 44): string {
  const shortened = path.replace(HOME_PREFIX_RE, "~");
  if (shortened.length <= max) return shortened;
  return `${shortened.slice(0, 14)}…${shortened.slice(-24)}`;
}

function ThemeSwitch() {
  const { mode, setMode } = useTheme();
  const items: MenuProps["items"] = (
    Object.keys(THEME_META) as ThemeMode[]
  ).map((key) => ({ key, icon: THEME_META[key].icon, label: THEME_META[key].label }));
  return (
    <Dropdown
      menu={{
        items,
        selectable: true,
        selectedKeys: [mode],
        onClick: ({ key }) => setMode(key as ThemeMode),
      }}
      trigger={["click"]}
      placement="bottomRight"
    >
      <Tooltip title="主题">
        {/* Header 背景固定为深色，图标用固定白色而非 ghost（深色算法下 ghost 会被反转成深色而不可见） */}
        <Button
          type="text"
          icon={THEME_META[mode].icon}
          aria-label="切换主题"
          style={{ color: "rgba(255, 255, 255, 0.88)" }}
        />
      </Tooltip>
    </Dropdown>
  );
}

export default function App() {
  const { message } = AntApp.useApp();
  const [contexts, setContexts] = useState<ContextInfo[]>([]);
  const [configPath, setConfigPath] = useState("");
  const [loading, setLoading] = useState(false);
  const [selected, setSelected] = useState<string[]>([]);
  const [searchText, setSearchText] = useState("");
  const [importOpen, setImportOpen] = useState(false);
  const [editName, setEditName] = useState<string | null>(null);
  const [renameName, setRenameName] = useState<string | null>(null);
  const [exportNames, setExportNames] = useState<string[] | null>(null);
  const [rawOpen, setRawOpen] = useState(false);
  const [rbacOpen, setRbacOpen] = useState(false);

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      const [list, path] = await Promise.all([ListContexts(), GetConfigPath()]);
      const next = list ?? [];
      setContexts(next);
      setConfigPath(path);
      setSelected((prev) => prev.filter((n) => next.some((c) => c.name === n)));
    } catch (e) {
      message.error(`加载 kubeconfig 失败：${errText(e)}`);
    } finally {
      setLoading(false);
    }
  }, [message]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  // Keep the table in sync with changes made outside this window,
  // e.g. switching the context from the system tray menu.
  useEffect(() => {
    const off = Events.On(KubeconfigChanged, () => {
      void refresh();
    });
    return () => {
      off();
    };
  }, [refresh]);

  const current = contexts.find((c) => c.current);

  // 纯前端过滤：只影响表格数据源，contexts 本身保持全量，
  // 供「当前」Tag、RenameModal 去重、RbacModal 等继续使用
  const filteredContexts = useMemo(() => {
    const q = searchText.trim().toLowerCase();
    if (!q) return contexts;
    return contexts.filter((c) =>
      [c.name, c.cluster, c.server, c.user, c.namespace].some((v) =>
        v.toLowerCase().includes(q),
      ),
    );
  }, [contexts, searchText]);
  const searching = searchText.trim().length > 0;

  const handleSwitch = async (name: string) => {
    try {
      await SwitchContext(name);
      message.success(`已切换当前 context：${name}`);
      await refresh();
    } catch (e) {
      message.error(errText(e));
    }
  };

  const handleCopyKubeconfig = async (name: string) => {
    try {
      const yaml = await ContextKubeconfig(name);
      await copyText(yaml);
      message.success(`已复制 ${name} 的 kubeconfig 到剪贴板`);
    } catch (e) {
      message.error(`复制失败：${errText(e)}`);
    }
  };

  const handleDelete = async (name: string, purge: boolean) => {
    try {
      await DeleteContext(name, purge);
      message.success(`已删除 context：${name}`);
      await refresh();
    } catch (e) {
      message.error(errText(e));
    }
  };

  return (
    <Layout style={{ minHeight: "100vh" }}>
      <Header style={{ display: "flex", alignItems: "center", gap: 12 }}>
        <Typography.Title level={5} style={{ color: "#fff", margin: 0, whiteSpace: "nowrap" }}>
          Kubeconfig Manager
        </Typography.Title>
        {current ? (
          <Tag color="green" style={{ marginInlineEnd: 0 }}>
            当前：{current.name}
          </Tag>
        ) : (
          <Tag style={{ marginInlineEnd: 0 }}>未设置当前 context</Tag>
        )}
        <div style={{ flex: 1 }} />
        <Tooltip title={configPath}>
          <Typography.Text
            code
            copyable={{ text: configPath }}
            style={{ color: "rgba(255, 255, 255, 0.65)" }}
          >
            {shortenPath(configPath)}
          </Typography.Text>
        </Tooltip>
        <ThemeSwitch />
      </Header>

      <Content style={{ padding: "16px 24px" }}>
        <Flex justify="space-between" align="center" style={{ marginBottom: 12 }}>
          <Space>
            <Button type="primary" icon={<UploadOutlined />} onClick={() => setImportOpen(true)}>
              导入配置
            </Button>
            <Button
              icon={<DownloadOutlined />}
              disabled={selected.length === 0}
              onClick={() => setExportNames(selected)}
            >
              导出选中（{selected.length}）
            </Button>
            <Button icon={<FileTextOutlined />} onClick={() => setRawOpen(true)}>
              查看原文
            </Button>
            <Button
              icon={<SafetyCertificateOutlined />}
              onClick={() => setRbacOpen(true)}
              disabled={contexts.length === 0}
            >
              用户授权
            </Button>
          </Space>
          <Space>
            <Input
              allowClear
              prefix={<SearchOutlined />}
              placeholder="搜索名称 / 集群 / 服务器 / 用户 / Namespace"
              style={{ width: 260 }}
              value={searchText}
              onChange={(e) => setSearchText(e.target.value)}
            />
            {searching && (
              <Typography.Text type="secondary">
                匹配 {filteredContexts.length} / {contexts.length}
              </Typography.Text>
            )}
            <Button icon={<ReloadOutlined />} onClick={() => void refresh()} loading={loading}>
              刷新
            </Button>
          </Space>
        </Flex>

        <ContextTable
          contexts={filteredContexts}
          loading={loading}
          selected={selected}
          onSelectedChange={setSelected}
          onSwitch={handleSwitch}
          onEdit={setEditName}
          onRename={setRenameName}
          onCopyKubeconfig={handleCopyKubeconfig}
          onExport={(names) => setExportNames(names)}
          onDelete={handleDelete}
          emptyText={searching && filteredContexts.length === 0 ? "未找到匹配的 context" : undefined}
        />
      </Content>

      <ImportModal
        open={importOpen}
        onClose={() => setImportOpen(false)}
        onImported={() => void refresh()}
      />
      <EditModal
        open={editName !== null}
        name={editName}
        onClose={() => setEditName(null)}
        onSaved={() => {
          setEditName(null);
          void refresh();
        }}
      />
      <RenameModal
        open={renameName !== null}
        name={renameName}
        existing={contexts.map((c) => c.name)}
        onClose={() => setRenameName(null)}
        onRenamed={() => {
          setRenameName(null);
          void refresh();
        }}
      />
      <ExportModal
        open={exportNames !== null}
        names={exportNames ?? []}
        onClose={() => setExportNames(null)}
      />
      <RawDrawer open={rawOpen} onClose={() => setRawOpen(false)} />
      <RbacModal
        open={rbacOpen}
        onClose={() => setRbacOpen(false)}
        contexts={contexts}
        defaultContext={selected.length === 1 ? selected[0] : (current?.name ?? null)}
      />
    </Layout>
  );
}
