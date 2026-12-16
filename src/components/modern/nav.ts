import {
  ArchiveIcon,
  HardDrive,
  KeySquare,
  LayoutDashboard,
  LucideIcon,
  Settings,
  Wrench,
} from "lucide-react";

export type NavItem = {
  title: string;
  path: string;
  icon: LucideIcon;
  exact?: boolean;
};

export type NavGroup = {
  label?: string;
  items: NavItem[];
};

// The sidebar's sections, shared by both designs' sidebars.
export const navGroups: NavGroup[] = [
  {
    items: [
      { title: "Dashboard", path: "/", icon: LayoutDashboard, exact: true },
    ],
  },
  {
    label: "Storage",
    items: [
      { title: "Buckets", path: "/buckets", icon: ArchiveIcon },
      { title: "Access keys", path: "/keys", icon: KeySquare },
    ],
  },
  {
    label: "Cluster",
    items: [
      { title: "Cluster", path: "/cluster", icon: HardDrive },
      { title: "Operations", path: "/operations", icon: Wrench },
    ],
  },
  {
    label: "System",
    items: [{ title: "Settings", path: "/settings", icon: Settings }],
  },
];

/** Whether a nav item is the page at `pathname` or one of its children. */
export const isNavItemActive = (item: NavItem, pathname: string) =>
  item.exact
    ? pathname === item.path
    : pathname === item.path || pathname.startsWith(item.path + "/");
