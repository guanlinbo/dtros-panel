import createClient from "openapi-fetch";
import type { paths } from "./schema.js";

export const createPanelClient = (baseUrl: string) =>
  createClient<paths>({ baseUrl });
