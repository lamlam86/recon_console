import {
  Boxes,
  ChartColumn,
  Funnel,
  House,
  ListChecks,
  Lock,
  type LucideIcon,
  Skull,
  Sparkles,
} from "lucide-react";

export type NavBadge = "new" | "soon";

export interface NavSubItem {
  id: string;
  title: string;
  url: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

interface NavItemBase {
  id: string;
  title: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

export interface NavMainLinkItem extends NavItemBase {
  url: string;
  subItems?: never;
}

export interface NavMainParentItem extends NavItemBase {
  subItems: NavSubItem[];
}

export type NavMainItem = NavMainLinkItem | NavMainParentItem;

export interface NavGroup {
  id: number;
  label?: string;
  items: NavMainItem[];
}

export const sidebarItems: NavGroup[] = [
  {
    id: 1,
    items: [
      { id: "dashboard", title: "Dashboard", url: "/dashboard", icon: House },
      { id: "chat", title: "Chat", url: "/chat", icon: Sparkles },
      { id: "tasks", title: "Tasks", url: "/function/tasks", icon: ListChecks },
      { id: "findings", title: "Bugs", url: "/function/findings", icon: Skull },
      { id: "reports", title: "Reports", url: "/function/tasks/reports", icon: ChartColumn },
      { id: "assets", title: "Assets", url: "/function/assets", icon: Boxes },
      { id: "intercept", title: "Interception Rules", url: "/system/intercept", icon: Funnel },
      { id: "asset-intercept", title: "Asset Interception", url: "/system/intercept/assets", icon: Lock },
    ],
  },
];
