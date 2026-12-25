import { createRoot } from "react-dom/client";
import "./lite.css";
import { App } from "./App";
import { applyLang } from "./i18n";

applyLang();
createRoot(document.getElementById("root")!).render(<App />);
