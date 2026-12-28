import { t } from "@/i18n";

export const THEME_MODE_OPTIONS = [
  { label: t("Light"), value: "light" },
  { label: t("Dark"), value: "dark" },
  { label: t("System"), value: "system" },
] as const;

export const THEME_MODE_VALUES = THEME_MODE_OPTIONS.map((o) => o.value);
export type ThemeMode = (typeof THEME_MODE_VALUES)[number];
export type ResolvedThemeMode = "light" | "dark";

// --- generated:themePresets:start ---

export const THEME_PRESET_OPTIONS = [
  {
    label: "Minuit",
    value: "minuit",
    primary: {
      light: "#b49aff",
      dark: "#b49aff",
    },
  },
  {
    label: "Crépuscule",
    value: "crepuscule",
    primary: {
      light: "#c2abff",
      dark: "#c2abff",
    },
  },
  {
    label: "Lavande",
    value: "lavande",
    primary: {
      light: "#6040ac",
      dark: "#6040ac",
    },
  },
] as const;

export const THEME_PRESET_VALUES = THEME_PRESET_OPTIONS.map((p) => p.value);

export type ThemePreset = (typeof THEME_PRESET_OPTIONS)[number]["value"];

// --- generated:themePresets:end ---

/** Lavande is the only light ARES theme; Minuit and Crépuscule are dark. */
export function isThemePresetLight(preset: string | null | undefined): boolean {
  return preset === "lavande";
}
