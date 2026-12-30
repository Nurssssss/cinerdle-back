import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router";
import { App } from "./App";
import { loadCatalog } from "./game/catalog";
import { GameClient } from "./game/client";
import { ClientContext } from "./game/context";
import "./styles/base.css";

const client = new GameClient();
void client.init();
void loadCatalog();

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <ClientContext value={client}>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </ClientContext>
  </StrictMode>,
);
