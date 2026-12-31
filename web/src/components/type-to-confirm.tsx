"use client";

import * as React from "react";

import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { t } from "@/i18n";

export const CONFIRM_WORD = "ARES";

export function TypeToConfirm({
  id,
  value,
  onChange,
  disabled,
}: {
  id: string;
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
}) {
  const matches = value === CONFIRM_WORD;
  return (
    <div className="space-y-1.5 rounded-md border border-destructive/30 bg-destructive/5 p-3">
      <Label htmlFor={id} className="text-xs">
        {t("Type {word} in uppercase to confirm", { word: CONFIRM_WORD })}
      </Label>
      <Input
        id={id}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={CONFIRM_WORD}
        autoComplete="off"
        spellCheck={false}
        disabled={disabled}
        aria-invalid={value !== "" && !matches}
        className="font-mono"
      />
    </div>
  );
}
