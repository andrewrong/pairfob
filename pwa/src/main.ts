import "./tailwind.css";
import "./style.scss";
import { startApplication } from "./app/bootstrap";
import { recordPageLoad } from "./lib/protocol/connection-diagnostics";

/**
 * Browser entry: styles plus one explicit lifecycle call. Hydration, the single
 * React mount, the platform listeners and the boot decision all belong to
 * `app/bootstrap.ts`.
 */
recordPageLoad();
startApplication();
