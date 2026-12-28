"use client";

import * as React from "react";

import { CheckIcon, PaletteIcon } from "lucide-react";

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { t } from "@/i18n";
import { persistPreference } from "@/lib/preferences/preferences-storage";
import { isThemePresetLight, THEME_PRESET_OPTIONS, type ThemePreset } from "@/lib/preferences/theme";
import { applyThemePreset } from "@/lib/preferences/theme-utils";
import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

// Small preview colors, read from the same palette values as ares-themes.css.
const THEME_PREVIEWS: Record<ThemePreset, { bg: string; panel: string; line: string; accent: string; text: string }> = {
  minuit: { bg: "#110F20", panel: "#1C192E", line: "#39354E", accent: "#B49AFF", text: "#E3E0EF" },
  crepuscule: { bg: "#242136", panel: "#302D45", line: "#504A6A", accent: "#C2ABFF", text: "#EDEAF6" },
  lavande: { bg: "#E4E1EF", panel: "#EFEDF6", line: "#C8C3D9", accent: "#6040AC", text: "#242136" },
};

const THEME_DESCRIPTIONS: Record<ThemePreset, string> = {
  minuit: t("Deep dark · the default ARES theme"),
  crepuscule: t("Softer dark with lighter greys"),
  lavande: t("Light and gentle lavender"),
};

export function AppearanceCard() {
  const themePreset = usePreferencesStore((s) => s.themePreset);
  const setThemePreset = usePreferencesStore((s) => s.setThemePreset);
  const setThemeMode = usePreferencesStore((s) => s.setThemeMode);

  const onSelect = React.useCallback(
    (preset: ThemePreset) => {
      const mode = isThemePresetLight(preset) ? "light" : "dark";
      applyThemePreset(preset);
      setThemePreset(preset);
      setThemeMode(mode);
      void persistPreference("theme_mode", mode);
      void persistPreference("theme_preset", preset);
    },
    [setThemeMode, setThemePreset],
  );

  return (
    <Card className="mb-4 break-inside-avoid md:mb-6">
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <PaletteIcon className="size-4" />
          {t("Appearance")}
        </CardTitle>
        <CardDescription>{t("Choose the interface theme. ARES saves your choice in this browser.")}</CardDescription>
      </CardHeader>
      <CardContent>
        <div role="radiogroup" aria-label={t("Appearance")} className="grid gap-3 sm:grid-cols-3">
          {THEME_PRESET_OPTIONS.map((option) => {
            const preview = THEME_PREVIEWS[option.value];
            const selected = themePreset === option.value;
            return (
              <button
                key={option.value}
                type="button"
                role="radio"
                aria-checked={selected}
                onClick={() => onSelect(option.value)}
                className="group flex flex-col gap-2 rounded-lg border border-border/70 bg-card/60 p-2 text-left transition-colors hover:border-primary/60 focus-visible:outline-2 focus-visible:outline-ring"
              >
                <span
                  aria-hidden="true"
                  className="relative flex h-20 w-full flex-col gap-1.5 overflow-hidden rounded-md border border-border/60 p-2"
                  style={{ backgroundColor: preview.bg }}
                >
                  <span className="h-1.5 w-8 rounded-full" style={{ backgroundColor: preview.accent }} />
                  <span className="flex flex-1 gap-1.5">
                    <span className="w-1/4 rounded-sm" style={{ backgroundColor: preview.panel }} />
                    <span className="flex flex-1 flex-col gap-1 rounded-sm p-1" style={{ backgroundColor: preview.panel }}>
                      <span className="h-1 w-3/4 rounded-full" style={{ backgroundColor: preview.line }} />
                      <span className="h-1 w-1/2 rounded-full" style={{ backgroundColor: preview.line }} />
                      <span className="mt-auto h-1.5 w-6 rounded-full" style={{ backgroundColor: preview.accent }} />
                    </span>
                  </span>
                  {selected && (
                    <span className="absolute right-1.5 top-1.5 flex size-4 items-center justify-center rounded-full bg-primary text-primary-foreground">
                      <CheckIcon className="size-2.5" />
                    </span>
                  )}
                </span>
                <span className="text-sm font-medium">{option.label}</span>
                <span className="text-muted-foreground text-xs">{THEME_DESCRIPTIONS[option.value]}</span>
              </button>
            );
          })}
        </div>
      </CardContent>
    </Card>
  );
}
