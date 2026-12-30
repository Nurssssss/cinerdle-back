import { createContext, useContext, useSyncExternalStore } from "react";
import type { GameClient } from "./client";

export const ClientContext = createContext<GameClient | null>(null);

export function useClient(): GameClient {
  const client = useContext(ClientContext);
  if (!client) throw new Error("ClientContext не задан");
  return client;
}

export function useAppState() {
  const client = useClient();
  return useSyncExternalStore(client.subscribe, client.getState);
}
