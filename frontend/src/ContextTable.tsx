import { useState } from "react";
import { App as AntApp, Button, Checkbox, Empty, Popconfirm, Space, Table, Tag, Tooltip, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import {
  CheckCircleOutlined,
  CopyOutlined,
  DeleteOutlined,
  DownloadOutlined,
  EditOutlined,
  FormOutlined,
} from "@ant-design/icons";
import { Resizable } from "react-resizable";
import type { ResizeCallbackData } from "react-resizable";
import type { ContextInfo } from "../bindings/github.com/daixijun/kubeconfig-manager/internal/kube/models";
import "react-resizable/css/styles.css";

const authColors: Record<string, string> = {
  token: "blue",
  basic: "purple",
  "client-cert": "cyan",
  exec: "orange",
};

interface Props {
  contexts: ContextInfo[];
  loading: boolean;
  selected: string[];
  onSelectedChange: (keys: string[]) => void;
  onSwitch: (name: string) => void;
  onEdit: (name: string) => void;
  onRename: (name: string) => void;
  onCopyKubeconfig: (name: string) => void;
  onExport: (names: string[]) => void;
  onDelete: (name: string, purge: boolean) => void;
  /** 搜索无结果等场景的自定义空态文案，缺省沿用「暂无 context」提示 */
  emptyText?: string;
}

type ResizableTitleProps = React.ThHTMLAttributes<HTMLTableCellElement> & {
  onResize?: (e: React.SyntheticEvent, data: ResizeCallbackData) => void;
  width?: number;
};

function ResizableTitle(props: ResizableTitleProps) {
  const { onResize, width, ...rest } = props;
  if (!width) {
    return <th {...rest} />;
  }
  return (
    <Resizable
      width={width}
      height={0}
      minConstraints={[60, 0]}
      handle={
        <span
          className="react-resizable-handle"
          onClick={(e) => e.stopPropagation()}
        />
      }
      onResize={onResize}
      draggableOpts={{ enableUserSelectHack: false }}
    >
      <th {...rest} />
    </Resizable>
  );
}

function IconAction({
  title,
  icon,
  danger,
  active,
  onClick,
}: {
  title: string;
  icon: React.ReactNode;
  danger?: boolean;
  /** 高亮标识态（如「当前 context」的勾）：仅展示，不可点击 */
  active?: boolean;
  onClick?: () => void;
}) {
  return (
    <Tooltip title={title} mouseEnterDelay={0.4}>
      <Button
        type="text"
        size="small"
        danger={danger}
        icon={icon}
        onClick={onClick}
        style={active ? { cursor: "default" } : undefined}
      />
    </Tooltip>
  );
}

function DeleteAction({ name, onDelete }: { name: string; onDelete: Props["onDelete"] }) {
  const { modal } = AntApp.useApp();
  const [purge, setPurge] = useState(true);

  const secondConfirm = () => {
    modal.confirm({
      title: "确认删除？此操作不可撤销",
      content: (
        <div style={{ maxWidth: 300 }}>
          将删除 context <Typography.Text strong>{name}</Typography.Text>
          {purge && "，并清理不再被引用的 cluster / user 条目"}。删除前会自动备份当前配置，但请谨慎操作。
        </div>
      ),
      okText: "确认删除",
      okButtonProps: { danger: true },
      cancelText: "再想想",
      autoFocusButton: "cancel",
      onOk: () => onDelete(name, purge),
    });
  };

  return (
    <Popconfirm
      title={`删除 context "${name}"？`}
      description={
        <div style={{ maxWidth: 220 }}>
          <Checkbox
            checked={purge}
            onChange={(e) => setPurge(e.target.checked)}
          >
            同时清理不再被引用的 cluster / user
          </Checkbox>
        </div>
      }
      okText="下一步"
      cancelText="取消"
      onConfirm={secondConfirm}
    >
      <Tooltip title="删除" mouseEnterDelay={0.4}>
        <Button type="text" size="small" danger icon={<DeleteOutlined />} />
      </Tooltip>
    </Popconfirm>
  );
}

function buildColumns(props: Props): ColumnsType<ContextInfo> {
  return [
  {
    title: "名称",
    dataIndex: "name",
    width: 260,
    fixed: "left",
    render: (name: string, record) => (
      <Tooltip title={name} mouseEnterDelay={0.4}>
        <Space size={6}>
          {/* 不限宽不省略，长名自动换行以完整展示；悬浮 Tooltip 兜底 */}
          <Typography.Text strong style={{ wordBreak: "break-all", whiteSpace: "normal" }}>
            {name}
          </Typography.Text>
          {record.current && <Tag color="green">当前</Tag>}
        </Space>
      </Tooltip>
    ),
  },
  {
    title: "API Server",
    dataIndex: "server",
    width: 280,
    ellipsis: true,
    render: (server: string) => (
      <Tooltip title={server || undefined} mouseEnterDelay={0.4}>
        <Typography.Text
          copyable={{ text: server, tooltips: ["复制", "已复制"] }}
          ellipsis
        >
          {server || "-"}
        </Typography.Text>
      </Tooltip>
    ),
  },
  {
    title: "用户",
    dataIndex: "user",
    width: 130,
    ellipsis: true,
  },
  {
    title: "Namespace",
    dataIndex: "namespace",
    width: 110,
    ellipsis: true,
    render: (ns: string) => (
      <Typography.Text type={ns === "default" ? "secondary" : undefined}>
        {ns || "-"}
      </Typography.Text>
    ),
  },
  {
    title: "凭证类型",
    dataIndex: "authType",
    width: 110,
    render: (v: string) => (
      <Tag color={authColors[v] ?? "default"}>{v || "none"}</Tag>
    ),
  },
  {
    title: "操作",
    key: "actions",
    width: 176,
    className: "actions-col",
    fixed: "right",
    render: (_, record) => (
      <Space size={0}>
        {record.current ? (
          <IconAction
            title="当前 context"
            active
            icon={<CheckCircleOutlined style={{ color: "#52c41a" }} />}
          />
        ) : (
          <IconAction
            title="切换为当前 context"
            icon={<CheckCircleOutlined />}
            onClick={() => props.onSwitch(record.name)}
          />
        )}
        <IconAction
          title="编辑"
          icon={<EditOutlined />}
          onClick={() => props.onEdit(record.name)}
        />
        <IconAction
          title="重命名"
          icon={<FormOutlined />}
          onClick={() => props.onRename(record.name)}
        />
        <IconAction
          title="复制 kubeconfig"
          icon={<CopyOutlined />}
          onClick={() => props.onCopyKubeconfig(record.name)}
        />
        <IconAction
          title="导出"
          icon={<DownloadOutlined />}
          onClick={() => props.onExport([record.name])}
        />
        <DeleteAction name={record.name} onDelete={props.onDelete} />
      </Space>
    ),
  },
  ];
}

export default function ContextTable(props: Props) {
  const { contexts, loading, selected, onSelectedChange } = props;
  const [columns, setColumns] = useState<ColumnsType<ContextInfo>>(() =>
    buildColumns(props),
  );

  const handleResize =
    (index: number) => (_e: React.SyntheticEvent, { size }: ResizeCallbackData) => {
      setColumns((prev) => {
        const next = [...prev];
        next[index] = { ...next[index], width: Math.max(size.width, 60) };
        return next;
      });
    };

  const resizableColumns = columns.map((col, i) => ({
    ...col,
    onHeaderCell: () => ({
      width: col.width as number,
      onResize: handleResize(i),
    }),
  }));

  return (
    <Table<ContextInfo>
      rowKey="name"
      columns={resizableColumns}
      dataSource={contexts}
      loading={loading}
      size="medium"
      tableLayout="fixed"
      scroll={{ x: 1106 }}
      components={{ header: { cell: ResizableTitle } }}
      rowClassName={(record) => (record.current ? "current-row" : "")}
      rowSelection={{
        columnWidth: 40,
        selectedRowKeys: selected,
        // 搜索过滤后 dataSource 只含可见行；保留不在视图中的已选 key，
        // 使「导出选中」等批量操作不因过滤而丢失勾选
        preserveSelectedRowKeys: true,
        onChange: (keys) => onSelectedChange(keys as string[]),
      }}
      pagination={false}
      locale={{
        emptyText:
          props.emptyText ?? (
            <Empty description="暂无 context，点击上方「导入配置」添加 kubeconfig" />
          ),
      }}
    />
  );
}
