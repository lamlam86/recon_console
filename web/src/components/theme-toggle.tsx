"use client";

import { Moon, Sun } from "lucide-react";

import { Button } from "@/components/ui/button";
import { persistPreference } from "@/lib/preferences/preferences-storage";
import { applyThemeMode } from "@/lib/preferences/theme-utils";
import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

export function ThemeToggle() {
  const themeMode = usePreferencesStore((s) => s.resolvedThemeMode);
  const setThemeMode = usePreferencesStore((s) => s.setThemeMode);

  const toggle = () => {
    const next = themeMode === "dark" ? "light" : "dark";
    applyThemeMode(next);
    setThemeMode(next);
    void persistPreference("theme_mode", next);
  };

  return (
    <Button size="icon" variant="ghost" aria-label="Toggle theme" title="Toggle theme" onClick={toggle}>
      {themeMode === "dark" ? <Moon className="size-4" /> : <Sun className="size-4" />}
    </Button>
  );
}
