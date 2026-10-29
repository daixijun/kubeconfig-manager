import type { ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { App as AntApp, ConfigProvider, theme as antdTheme } from "antd";
import zhCN from "antd/locale/zh_CN";
import App from "./App";
import { ThemeProvider, useTheme } from "./theme";
import "./app.css";

function ThemedConfigProvider({ children }: { children: ReactNode }) {
  const { resolved } = useTheme();
  return (
    <ConfigProvider
      locale={zhCN}
      theme={{
        token: { borderRadius: 6 },
        algorithm: resolved === "dark" ? antdTheme.darkAlgorithm : antdTheme.defaultAlgorithm,
      }}
    >
      {children}
    </ConfigProvider>
  );
}

createRoot(document.getElementById("root")!).render(
  <ThemeProvider>
    <ThemedConfigProvider>
      <AntApp>
        <App />
      </AntApp>
    </ThemedConfigProvider>
  </ThemeProvider>,
);
