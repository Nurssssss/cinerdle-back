import react from "@vitejs/plugin-react";
import { loadEnv, type Plugin } from "vite";
import { defineConfig } from "vitest/config";
import { APP_DESCRIPTION, APP_NAME } from "./src/config.ts";

/** Подставляет название и описание в index.html из единственного места. */
const appHtml: Plugin = {
  name: "app-html",
  transformIndexHtml: (source) =>
    source.replaceAll("__APP_NAME__", APP_NAME).replaceAll("__APP_DESCRIPTION__", APP_DESCRIPTION),
};

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, ".", "VITE_");
  const target = env.VITE_API_TARGET || "http://localhost:8080";
  // Бэкенд сверяет Origin со своим адресом. Подменяем его только у запросов с самого
  // dev-сервера: чужой сайт по-прежнему получит отказ.
  const backendOrigin = env.VITE_API_ORIGIN || new URL(target).origin;
  const isOwn = (origin: string | undefined, host: string | undefined) =>
    !!origin && !!host && (origin === `http://${host}` || origin === `https://${host}`);

  return {
    plugins: [react(), appHtml],
    server: {
      proxy: {
        "/api": {
          target,
          changeOrigin: true,
          ws: true,
          configure(proxy) {
            proxy.on("proxyReq", (out, req) => {
              if (isOwn(req.headers.origin, req.headers.host)) out.setHeader("origin", backendOrigin);
            });
            proxy.on("proxyReqWs", (out, req) => {
              if (isOwn(req.headers.origin, req.headers.host)) out.setHeader("origin", backendOrigin);
            });
          },
        },
      },
    },
    test: { environment: "jsdom", include: ["src/**/*.test.{ts,tsx}"], setupFiles: "src/test/setup.ts", restoreMocks: true },
  };
});
