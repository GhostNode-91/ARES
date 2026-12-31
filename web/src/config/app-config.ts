import { t } from "@/i18n";

import packageJson from "../../package.json";

const currentYear = new Date().getFullYear();

export const APP_CONFIG = {
  name: "ARES",
  version: packageJson.version,
  copyright: `© ${currentYear}, ARES.`,
  slogan: t("Your pentest starts with one sentence."),
  meta: {
    title: t("ARES — Autonomous Penetration Testing Console"),
    description: t("Console for the LLM-driven autonomous penetration testing system"),
  },
};
