"use client";

import * as React from "react";
import Box from "@mui/material/Box";
import Drawer from "@mui/material/Drawer";
import List from "@mui/material/List";
import ListItem from "@mui/material/ListItem";
import ListItemButton from "@mui/material/ListItemButton";
import ListItemText from "@mui/material/ListItemText";
import Typography from "@mui/material/Typography";
import InputBase from "@mui/material/InputBase";
import OutlinedInput from "@mui/material/OutlinedInput";
import InputLabel from "@mui/material/InputLabel";
import FormControl from "@mui/material/FormControl";
import Chip from "@mui/material/Chip";
import Divider from "@mui/material/Divider";
import Tooltip from "@mui/material/Tooltip";
import Button from "@mui/material/Button";
import Avatar from "@mui/material/Avatar";
import CircularProgress from "@mui/material/CircularProgress";
import Alert from "@mui/material/Alert";
import Snackbar from "@mui/material/Snackbar";
import SearchIcon from "@mui/icons-material/Search";
import ClearIcon from "@mui/icons-material/Clear";
import IconButton from "@mui/material/IconButton";
import LogoutIcon from "@mui/icons-material/Logout";
import LoginIcon from "@mui/icons-material/Login";
import WarehouseIcon from "@mui/icons-material/Warehouse";
import GridViewIcon from "@mui/icons-material/GridView";
import BarChartIcon from "@mui/icons-material/BarChart";
import PrecisionManufacturingIcon from "@mui/icons-material/PrecisionManufacturing";
import MenuBookOutlinedIcon from "@mui/icons-material/MenuBookOutlined";
import BugReportOutlinedIcon from "@mui/icons-material/BugReportOutlined";
import PolicyOutlinedIcon from "@mui/icons-material/PolicyOutlined";
import TerminalOutlinedIcon from "@mui/icons-material/TerminalOutlined";
import ExtensionOutlinedIcon from "@mui/icons-material/ExtensionOutlined";
import SmartToyOutlinedIcon from "@mui/icons-material/SmartToyOutlined";
import ViewModuleOutlinedIcon from "@mui/icons-material/ViewModuleOutlined";
import CloudOutlinedIcon from "@mui/icons-material/CloudOutlined";
import Inventory2OutlinedIcon from "@mui/icons-material/Inventory2Outlined";
import HubOutlinedIcon from "@mui/icons-material/HubOutlined";
import AccountTreeOutlinedIcon from "@mui/icons-material/AccountTreeOutlined";
import LightModeIcon from "@mui/icons-material/LightMode";
import DarkModeIcon from "@mui/icons-material/DarkMode";
import Link from "next/link";
import useMediaQuery from "@mui/material/useMediaQuery";
import ChevronLeftIcon from "@mui/icons-material/ChevronLeft";
import RateReviewOutlinedIcon from "@mui/icons-material/RateReviewOutlined";
import { TOGGLE_SIDEBAR_EVENT } from "@/components/MobileSidebarButton";
import NeedsReviewDrawer, { OPEN_NEEDS_REVIEW_EVENT } from "@/components/NeedsReviewDrawer";
import { BRAND_BLUE } from "@/lib/brand";
import { useTheme, useColorScheme } from "@mui/material/styles";
import { useRouter, useSearchParams, usePathname } from "next/navigation";
import { useEffect, useRef, useState, useCallback } from "react";

const DRAWER_WIDTH = 260;
const COLLAPSED_WIDTH = 56;
const SIDEBAR_COLLAPSED_COOKIE = "opendepot_sidebar_collapsed";
const SIDEBAR_COLLAPSED_STORAGE_KEY = "opendepot.sidebar.collapsed";

const REGISTRY_KIND_LINKS: { label: string; kind: string; icon: typeof GridViewIcon }[] = [
  { label: "Agents", kind: "agent", icon: SmartToyOutlinedIcon },
  { label: "Skills", kind: "skill", icon: ExtensionOutlinedIcon },
  { label: "Modules", kind: "module", icon: ViewModuleOutlinedIcon },
  { label: "Providers", kind: "provider", icon: CloudOutlinedIcon },
  { label: "OCI artifacts", kind: "ociartifact", icon: Inventory2OutlinedIcon },
  { label: "MCP servers", kind: "mcpserver", icon: HubOutlinedIcon },
];
const SIDEBAR_PREFERENCE_MAX_AGE = 60 * 60 * 24 * 365;
interface Namespace {
  name: string;
  public: boolean;
}

interface UserInfo {
  email: string;
  name?: string;
}

interface SidebarProps {
  initialNamespaces?: Namespace[];
  userInfo?: UserInfo | null;
  devTokenEnabled?: boolean;
  securityPoliciesEnabled?: boolean;
  initialCollapsed?: boolean;
}

export default function Sidebar({
  initialNamespaces = [],
  userInfo = null,
  devTokenEnabled = false,
  securityPoliciesEnabled = false,
  initialCollapsed = false,
}: SidebarProps) {
  const router = useRouter();
  const pathname = usePathname();
  const searchParams = useSearchParams();

  const currentQ = searchParams.get("q") ?? "";
  const currentNs = searchParams.get("namespace") ?? "";
  const currentKind = searchParams.get("kind") ?? "";

  const [searchValue, setSearchValue] = useState(currentQ);
  const expandedDrawerRef = useRef<HTMLDivElement>(null);
  const focusSearchOnExpand = useRef(false);
  const [namespaces, setNamespaces] = useState<Namespace[]>(initialNamespaces);

  // Dev token input state
  const [devToken, setDevToken] = useState("");
  const [devTokenSaving, setDevTokenSaving] = useState(false);
  const [devTokenMessage, setDevTokenMessage] = useState<{ type: "success" | "error"; text: string } | null>(null);

  // Sign-out toast — logout is handled client-side so the user never navigates
  // away to a dedicated /auth/logout page.
  const [logoutToastOpen, setLogoutToastOpen] = useState(false);

  // Fetch namespaces client-side if none passed as props
  useEffect(() => {
    if (pathname !== "/") return;
    if (initialNamespaces.length > 0) return;
    fetch(`/api/namespaces`, { cache: "no-store" })
      .then((r) => r.json())
      .then((data: { items: Namespace[] }) => {
        setNamespaces(data.items ?? []);
      })
      .catch(() => {/* silent */});
  }, [initialNamespaces, pathname]);

  const navigate = useCallback(
    (updates: Record<string, string | null>) => {
      const params = new URLSearchParams(searchParams.toString());
      for (const [k, v] of Object.entries(updates)) {
        if (v === null || v === "") {
          params.delete(k);
        } else {
          params.set(k, v);
        }
      }
      // Reset to page 1 on filter change
      params.delete("page");
      router.push(`/?${params.toString()}`);
    },
    [router, searchParams],
  );

  const handleSearchSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    navigate({ q: searchValue });
  };

  const handleClearSearch = () => {
    setSearchValue("");
    navigate({ q: null });
  };

  const handleSaveDevToken = async () => {
    if (!devToken.trim()) return;
    setDevTokenSaving(true);
    setDevTokenMessage(null);
    try {
      const res = await fetch("/auth/dev-token", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ token: devToken.trim() }),
      });
      if (res.ok) {
        setDevTokenMessage({ type: "success", text: "Token saved. Refreshing…" });
        setTimeout(() => router.refresh(), 800);
      } else {
        const data = (await res.json()) as { error?: string };
        setDevTokenMessage({ type: "error", text: data.error ?? "Failed to save token." });
      }
    } catch {
      setDevTokenMessage({ type: "error", text: "Network error." });
    } finally {
      setDevTokenSaving(false);
    }
  };

  const handleLogout = async () => {
    try {
      await fetch("/auth/logout");
    } catch {
      // ignore — still clear client state and redirect below
    }
    setLogoutToastOpen(true);
    setTimeout(() => {
      router.push("/");
      router.refresh();
    }, 800);
  };

  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down("sm"));
  const [mobileOpen, setMobileOpen] = useState(false);
  const [needsReviewOpen, setNeedsReviewOpen] = useState(false);
  const [collapsed, setCollapsed] = useState(initialCollapsed);

  useEffect(() => {
    try {
      const saved = localStorage.getItem(SIDEBAR_COLLAPSED_STORAGE_KEY);
      if (saved === "true" || saved === "false") {
        setCollapsed(saved === "true");
      }
    } catch {
      // Storage can be unavailable in privacy-restricted browser contexts.
    }
  }, []);

  useEffect(() => {
    const toggleSidebar = () => setMobileOpen((prev) => !prev);
    window.addEventListener(TOGGLE_SIDEBAR_EVENT, toggleSidebar);
    return () => window.removeEventListener(TOGGLE_SIDEBAR_EVENT, toggleSidebar);
  }, []);

  useEffect(() => {
    const openDrawer = () => setNeedsReviewOpen(true);
    window.addEventListener(OPEN_NEEDS_REVIEW_EVENT, openDrawer);
    return () => window.removeEventListener(OPEN_NEEDS_REVIEW_EVENT, openDrawer);
  }, []);

  const updateCollapsedPreference = useCallback((value: boolean) => {
    setCollapsed(value);
    document.cookie = `${SIDEBAR_COLLAPSED_COOKIE}=${value}; path=/; max-age=${SIDEBAR_PREFERENCE_MAX_AGE}; samesite=lax`;
    try {
      localStorage.setItem(SIDEBAR_COLLAPSED_STORAGE_KEY, String(value));
    } catch {
      // The in-memory state and cookie still preserve the preference when available.
    }
  }, []);

  // The collapsed rail has no room for the search field, so its search button opens the sidebar on it.
  const expandToSearch = () => {
    focusSearchOnExpand.current = true;
    updateCollapsedPreference(false);
  };

  // The drawer content also renders in the mobile drawer, so the field is looked up inside the desktop one.
  useEffect(() => {
    if (collapsed || !focusSearchOnExpand.current) return;
    focusSearchOnExpand.current = false;
    expandedDrawerRef.current?.querySelector<HTMLInputElement>("[data-sidebar-search]")?.focus();
  }, [collapsed]);

  const openNeedsReview = () => {
    if (isMobile) {
      setMobileOpen(false);
    }
    setNeedsReviewOpen(true);
  };

  const collapseSidebar = () => {
    if (isMobile) {
      setMobileOpen(false);

      return;
    }

    updateCollapsedPreference(true);
  };

  const { mode, systemMode, setMode } = useColorScheme();
  const resolvedMode = mode === "system" ? systemMode : mode;
  const [colorModeMounted, setColorModeMounted] = useState(false);

  useEffect(() => {
    setColorModeMounted(true);
  }, []);

  const toggleColorMode = () => {
    setMode(resolvedMode === "dark" ? "light" : "dark");
  };

  // Primary-tinted overlay used for the "selected" nav item state. Built from
  // the CSS variable's channel so it automatically follows whichever color
  // scheme (and therefore which brand hue leads primary) is active.
  const primaryTintChannel = theme.vars?.palette.primary.mainChannel;
  const selectedBg = primaryTintChannel ? `rgba(${primaryTintChannel} / 0.12)` : "rgba(3,222,184,0.12)";
  const selectedHoverBg = primaryTintChannel ? `rgba(${primaryTintChannel} / 0.18)` : "rgba(3,222,184,0.18)";
  const hoverTintBg = primaryTintChannel ? `rgba(${primaryTintChannel} / 0.1)` : "rgba(3,222,184,0.1)";
  const secondaryLightChannel = theme.vars?.palette.secondary.lightChannel;
  const secondaryTintBorder = secondaryLightChannel ? `rgba(${secondaryLightChannel} / 0.3)` : "rgba(3,222,184,0.3)";

  const isOnHome = pathname === "/";

  // Derive avatar initials from name or email
  const avatarInitials = userInfo
    ? userInfo.name
      ? userInfo.name
          .split(" ")
          .slice(0, 2)
          .map((w) => w[0]?.toUpperCase() ?? "")
          .join("")
      : (userInfo.email[0] ?? "").toUpperCase()
    : "";

  // Light-mode logo treatments key off the data-mui-color-scheme attribute in CSS,
  // not React state, so the first paint matches the final look without a swap.
  const drawerContent = (
    <Box sx={{ display: "flex", flexDirection: "column", height: "100%" }}>
      {/* Logo + Branding */}
      <Box
        sx={{
          display: "flex",
          alignItems: "center",
          justifyContent: "space-between",
          px: 2,
          py: 1.75,
          minHeight: 57,
          borderBottom: "1px solid",
          borderColor: "divider",
          "[data-mui-color-scheme='light'] &": { bgcolor: BRAND_BLUE, borderBottomColor: BRAND_BLUE },
        }}
      >
        <Box
          component={Link}
          href="/"
          sx={{ display: "flex", alignItems: "center", gap: 1, textDecoration: "none", "&:hover": { opacity: 0.85 } }}
        >
          <Box
            component="img"
            src="/img/opendepot_dark_mode.svg"
            alt="OpenDepot"
            sx={{ height: "1.75rem", width: "auto", "[data-mui-color-scheme='light'] &": { display: "none" } }}
          />
          <Box
            component="img"
            src="/img/opendepot_white.svg"
            alt="OpenDepot"
            sx={{ display: "none", height: "1.75rem", width: "auto", "[data-mui-color-scheme='light'] &": { display: "block" } }}
          />
        </Box>
        <Tooltip title="Collapse sidebar" placement="right">
          <IconButton
            size="small"
            onClick={collapseSidebar}
            sx={{
              color: "text.secondary",
              "&:hover": { color: "text.primary" },
              "[data-mui-color-scheme='light'] &": { color: "#FFFFFF" },
              "[data-mui-color-scheme='light'] &:hover": { color: "#FFFFFF", bgcolor: "rgba(255,255,255,0.12)" },
              flexShrink: 0,
            }}
          >
            <ChevronLeftIcon sx={{ fontSize: 18 }} />
          </IconButton>
        </Tooltip>
      </Box>

      {/* Search */}
      <Box sx={{ px: 1.5, py: 1.5 }}>
        <Box
          component="form"
          onSubmit={handleSearchSubmit}
          sx={{
            display: "flex",
            alignItems: "center",
            gap: 0.5,
            background: "action.hover",
            border: "1px solid",
            borderColor: "divider",
            borderRadius: "6px",
            px: 1.5,
            py: 0.5,
            "&:focus-within": {
              borderColor: "primary.main",
              background: selectedBg,
            },
          }}
        >
          <SearchIcon sx={{ fontSize: 16, color: "text.secondary", flexShrink: 0 }} />
          <InputBase
            inputProps={{ "data-sidebar-search": "" }}
            placeholder="Search resources…"
            value={searchValue}
            onChange={(e) => setSearchValue(e.target.value)}
            sx={{
              flex: 1,
              fontSize: "0.8125rem",
              color: "text.primary",
              "& input": { padding: 0 },
            }}
          />
          {searchValue && (
            <IconButton size="small" onClick={handleClearSearch} sx={{ p: 0.25 }}>
              <ClearIcon sx={{ fontSize: 14, color: "text.secondary" }} />
            </IconButton>
          )}
        </Box>
      </Box>

      {/* Navigation */}
      <Box sx={{ overflowY: "auto", flex: 1 }}>
        {/* Pages */}
        <List dense disablePadding sx={{ pt: 1 }}>
          <ListItem disablePadding>
            <ListItemButton
              component={Link}
              href="/"
              selected={isOnHome && !currentKind}
              sx={{
                mx: 1,
                borderRadius: "6px",
                py: 0.5,
                "&.Mui-selected": { background: selectedBg, color: "primary.main" },
                "&.Mui-selected:hover": { background: selectedHoverBg },
              }}
            >
              <GridViewIcon sx={{ fontSize: 16, mr: 1, opacity: 0.8 }} />
              <ListItemText
                primary="Registry"
                primaryTypographyProps={{ fontSize: "0.8125rem", fontWeight: isOnHome && !currentKind ? 600 : 400 }}
              />
            </ListItemButton>
          </ListItem>
          {REGISTRY_KIND_LINKS.map((item) => {
            const Icon = item.icon;
            const selected = isOnHome && currentKind === item.kind;
            return (
              <ListItem key={item.kind} disablePadding>
                <ListItemButton
                  component={Link}
                  href={`/?kind=${item.kind}`}
                  selected={selected}
                  sx={{
                    mx: 1,
                    ml: 3,
                    borderRadius: "6px",
                    py: 0.5,
                    "&.Mui-selected": { background: selectedBg, color: "primary.main" },
                    "&.Mui-selected:hover": { background: selectedHoverBg },
                  }}
                >
                  <Icon sx={{ fontSize: 16, mr: 1, opacity: 0.8 }} />
                  <ListItemText
                    primary={item.label}
                    primaryTypographyProps={{ fontSize: "0.8125rem", fontWeight: selected ? 600 : 400 }}
                  />
                </ListItemButton>
              </ListItem>
            );
          })}
          <ListItem disablePadding>
            <ListItemButton
              component={Link}
              href="/assembly"
              selected={pathname === "/assembly"}
              sx={{
                mx: 1,
                borderRadius: "6px",
                py: 0.5,
                "&.Mui-selected": { background: selectedBg, color: "primary.main" },
                "&.Mui-selected:hover": { background: selectedHoverBg },
              }}
            >
              <PrecisionManufacturingIcon sx={{ fontSize: 16, mr: 1, opacity: 0.8 }} />
              <ListItemText
                primary="Assembly Line"
                primaryTypographyProps={{ fontSize: "0.8125rem", fontWeight: pathname === "/assembly" ? 600 : 400 }}
              />
            </ListItemButton>
          </ListItem>
          <ListItem disablePadding>
            <ListItemButton
              component={Link}
              href="/assembly/schematics"
              selected={pathname === "/assembly/schematics"}
              sx={{
                mx: 1,
                borderRadius: "6px",
                py: 0.5,
                "&.Mui-selected": { background: selectedBg, color: "primary.main" },
                "&.Mui-selected:hover": { background: selectedHoverBg },
              }}
            >
              <AccountTreeOutlinedIcon sx={{ fontSize: 16, mr: 1, opacity: 0.8 }} />
              <ListItemText
                primary="Schematics"
                primaryTypographyProps={{ fontSize: "0.8125rem", fontWeight: pathname === "/assembly/schematics" ? 600 : 400 }}
              />
            </ListItemButton>
          </ListItem>
          <ListItem disablePadding>
            <ListItemButton
              component={Link}
              href="/depots"
              selected={pathname === "/depots"}
              sx={{
                mx: 1,
                borderRadius: "6px",
                py: 0.5,
                "&.Mui-selected": { background: selectedBg, color: "primary.main" },
                "&.Mui-selected:hover": { background: selectedHoverBg },
              }}
            >
              <WarehouseIcon sx={{ fontSize: 16, mr: 1, opacity: 0.8 }} />
              <ListItemText
                primary="Depots"
                primaryTypographyProps={{ fontSize: "0.8125rem", fontWeight: pathname === "/depots" ? 600 : 400 }}
              />
            </ListItemButton>
          </ListItem>
          <ListItem disablePadding>
            <ListItemButton
              component={Link}
              href="/stats"
              selected={pathname === "/stats"}
              sx={{
                mx: 1,
                borderRadius: "6px",
                py: 0.5,
                "&.Mui-selected": { background: selectedBg, color: "primary.main" },
                "&.Mui-selected:hover": { background: selectedHoverBg },
              }}
            >
              <BarChartIcon sx={{ fontSize: 16, mr: 1, opacity: 0.8 }} />
              <ListItemText
                primary="Stats"
                primaryTypographyProps={{ fontSize: "0.8125rem", fontWeight: pathname === "/stats" ? 600 : 400 }}
              />
            </ListItemButton>
          </ListItem>
          {securityPoliciesEnabled && (
            <>
              <ListItem disablePadding>
                <ListItemButton
                  component={Link}
                  href="/security-policies"
                  selected={pathname.startsWith("/security-policies")}
                  sx={{
                    mx: 1,
                    borderRadius: "6px",
                    py: 0.5,
                    "&.Mui-selected": { background: selectedBg, color: "primary.main" },
                    "&.Mui-selected:hover": { background: selectedHoverBg },
                  }}
                >
                  <PolicyOutlinedIcon sx={{ fontSize: 16, mr: 1, opacity: 0.8 }} />
                  <ListItemText
                    primary="Security Policies"
                    primaryTypographyProps={{
                      fontSize: "0.8125rem",
                      fontWeight: pathname.startsWith("/security-policies") ? 600 : 400,
                    }}
                  />
                </ListItemButton>
              </ListItem>
              <ListItem disablePadding>
                <ListItemButton
                  onClick={openNeedsReview}
                  sx={{
                    mx: 1,
                    ml: 3,
                    borderRadius: "6px",
                    py: 0.5,
                  }}
                >
                  <RateReviewOutlinedIcon sx={{ fontSize: 16, mr: 1, opacity: 0.8 }} />
                  <ListItemText
                    primary="Needs review"
                    primaryTypographyProps={{ fontSize: "0.8125rem" }}
                  />
                </ListItemButton>
              </ListItem>
            </>
          )}
          <Divider sx={{ mx: 2, my: 1 }} />
          <ListItem disablePadding>
            <ListItemButton
              component={Link}
              href="/cli"
              selected={pathname.startsWith("/cli")}
              sx={{
                mx: 1,
                borderRadius: "6px",
                py: 0.5,
                "&.Mui-selected": { background: selectedBg, color: "primary.main" },
                "&.Mui-selected:hover": { background: selectedHoverBg },
              }}
            >
              <TerminalOutlinedIcon sx={{ fontSize: 16, mr: 1, opacity: 0.8 }} />
              <ListItemText primary="Download CLI" primaryTypographyProps={{ fontSize: "0.8125rem" }} />
            </ListItemButton>
          </ListItem>
          <ListItem disablePadding>
            <ListItemButton
              component="a"
              href="/docs"
              target="_blank"
              rel="noopener noreferrer"
              sx={{ mx: 1, borderRadius: "6px", py: 0.5 }}
            >
              <MenuBookOutlinedIcon sx={{ fontSize: 16, mr: 1, opacity: 0.8 }} />
              <ListItemText primary="Documentation" primaryTypographyProps={{ fontSize: "0.8125rem" }} />
            </ListItemButton>
          </ListItem>
          <ListItem disablePadding>
            <ListItemButton
              component="a"
              href="https://github.com/tonedefdev/opendepot/issues"
              target="_blank"
              rel="noopener noreferrer"
              sx={{ mx: 1, borderRadius: "6px", py: 0.5 }}
            >
              <BugReportOutlinedIcon sx={{ fontSize: 16, mr: 1, opacity: 0.8 }} />
              <ListItemText primary="Report an issue" primaryTypographyProps={{ fontSize: "0.8125rem" }} />
            </ListItemButton>
          </ListItem>
        </List>

        {/* Namespace filter */}
        {namespaces.length > 0 && (
          <>
            <Divider sx={{ mx: 2, my: 1 }} />
            <Box sx={{ px: 2, pt: 1, pb: 1, display: "flex", alignItems: "center", justifyContent: "space-between" }}>
              <Typography
                variant="caption"
                sx={{ color: "text.secondary", fontWeight: 600 }}
              >
                Namespace
              </Typography>
              {currentNs && (
                <Tooltip title="Clear filter">
                  <IconButton size="small" onClick={() => navigate({ namespace: null })} sx={{ p: 0 }}>
                    <ClearIcon sx={{ fontSize: 12, color: "text.secondary" }} />
                  </IconButton>
                </Tooltip>
              )}
            </Box>
            <List dense disablePadding>
              {namespaces.map((ns) => (
                <ListItem key={ns.name} disablePadding>
                  <ListItemButton
                    selected={currentNs === ns.name}
                    onClick={() => isOnHome && navigate({ namespace: currentNs === ns.name ? null : ns.name })}
                    sx={{
                      mx: 1,
                      borderRadius: "6px",
                      py: 0.4,
                      "&.Mui-selected": {
                        background: selectedBg,
                        color: "primary.main",
                      },
                      "&.Mui-selected:hover": {
                        background: selectedHoverBg,
                      },
                    }}
                  >
                    <ListItemText
                      primary={ns.name}
                      primaryTypographyProps={{
                        fontSize: "0.8125rem",
                        fontFamily: "var(--od-font-mono)",
                        fontWeight: currentNs === ns.name ? 600 : 400,
                        noWrap: true,
                      }}
                    />
                    {ns.public && (
                      <Chip
                        label="pub"
                        size="small"
                        sx={{
                          fontSize: "0.65rem",
                          height: 18,
                          "& .MuiChip-label": { px: 0.75 },
                          color: "secondary.light",
                          borderColor: secondaryTintBorder,
                          '[data-mui-color-scheme="light"] &': {
                            color: "#fff",
                            bgcolor: "secondary.light",
                            borderColor: "secondary.light",
                          },
                        }}
                        variant="outlined"
                      />
                    )}
                  </ListItemButton>
                </ListItem>
              ))}
            </List>
          </>
        )}
      </Box>

      {/* Footer — Auth + Dev Token */}
      <Box sx={{ borderTop: "1px solid", borderColor: "divider" }}>
        {/* Appearance toggle */}
        <Box sx={{ px: 1.5, pt: 1.25, pb: 0.5, display: "flex", alignItems: "center", justifyContent: "space-between" }}>
          <Typography
            variant="caption"
            sx={{ color: "text.secondary", fontWeight: 600 }}
          >
            Appearance
          </Typography>
          <Tooltip title={colorModeMounted && resolvedMode === "dark" ? "Switch to light mode" : "Switch to dark mode"}>
            <IconButton
              onClick={toggleColorMode}
              aria-label="Toggle color mode"
              size="small"
              sx={{ color: "text.secondary", "&:hover": { bgcolor: hoverTintBg, color: "primary.main" } }}
            >
              <DarkModeIcon sx={{ fontSize: 16, "[data-mui-color-scheme='dark'] &": { display: "none" } }} />
              <LightModeIcon sx={{ fontSize: 16, display: "none", "[data-mui-color-scheme='dark'] &": { display: "block" } }} />
            </IconButton>
          </Tooltip>
        </Box>

        {/* Dev token input (only when enabled) */}
        {devTokenEnabled && (
          <Box sx={{ px: 1.5, pt: 1.5, pb: 1 }}>
            <Typography
              variant="caption"
              sx={{ color: "text.secondary", fontWeight: 600, display: "block", mb: 0.75 }}
            >
              Dev Token
            </Typography>
            <FormControl fullWidth size="small" variant="outlined">
              <InputLabel htmlFor="dev-token-input" sx={{ fontSize: "0.75rem" }}>
                Bearer token
              </InputLabel>
              <OutlinedInput
                id="dev-token-input"
                inputProps={{ "data-testid": "dev-token-input" }}
                label="Bearer token"
                value={devToken}
                onChange={(e) => setDevToken(e.target.value)}
                onKeyDown={(e) => { if (e.key === "Enter") { void handleSaveDevToken(); }}}
                sx={{ fontSize: "0.75rem" }}
                endAdornment={
                  devTokenSaving ? (
                    <CircularProgress size={14} />
                  ) : (
                    <Tooltip title="Save token">
                      <IconButton size="small" onClick={() => void handleSaveDevToken()} disabled={!devToken.trim()}>
                        <LoginIcon sx={{ fontSize: 14 }} />
                      </IconButton>
                    </Tooltip>
                  )
                }
              />
            </FormControl>
            {devTokenMessage && (
              <Alert severity={devTokenMessage.type} sx={{ mt: 0.5, py: 0, fontSize: "0.7rem" }}>
                {devTokenMessage.text}
              </Alert>
            )}
          </Box>
        )}

        {/* Auth area */}
        <Box sx={{ px: 1.5, py: 1.25 }}>
          {userInfo ? (
            /* Signed-in state */
            <Box sx={{ display: "flex", alignItems: "center", gap: 1 }}>
              <Avatar
                sx={{
                  width: 28,
                  height: 28,
                  fontSize: "0.7rem",
                  bgcolor: "primary.main",
                  flexShrink: 0,
                }}
              >
                {avatarInitials}
              </Avatar>
              <Box sx={{ flex: 1, minWidth: 0 }}>
                {userInfo.name && (
                  <Typography variant="caption" sx={{ color: "text.primary", fontWeight: 600, display: "block", lineHeight: 1.2, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                    {userInfo.name}
                  </Typography>
                )}
                <Typography variant="caption" sx={{ color: "text.secondary", fontSize: "0.7rem", display: "block", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                  {userInfo.email}
                </Typography>
              </Box>
              <Tooltip title="Sign out">
                <IconButton
                  onClick={() => void handleLogout()}
                  size="small"
                  aria-label="Sign out"
                  sx={{ flexShrink: 0, color: "text.secondary", "&:hover": { color: "error.main" } }}
                >
                  <LogoutIcon sx={{ fontSize: 16 }} />
                </IconButton>
              </Tooltip>
            </Box>
          ) : (
            /* Signed-out state */
            <Button
              component="a"
              href="/login"
              variant="outlined"
              size="small"
              fullWidth
              startIcon={<LoginIcon sx={{ fontSize: 14 }} />}
              sx={{ fontSize: "0.8rem", py: 0.5 }}
            >
              Sign in
            </Button>
          )}
        </Box>
      </Box>
    </Box>
  );

  const collapsedContent = (
    <Box sx={{ display: "flex", flexDirection: "column", height: "100%", alignItems: "center", pt: 0, pb: 1, gap: 0.5 }}>
      <Tooltip title="Click to expand" placement="right">
        <IconButton
          onClick={() => updateCollapsedPreference(false)}
          aria-label="Expand sidebar"
          sx={{
            display: "flex",
            alignItems: "center",
            justifyContent: "center",
            width: "100%",
            height: 57,
            mb: "-5px",
            p: 0,
            borderRadius: 0,
            flexShrink: 0,
            "&:hover": { opacity: 0.85, bgcolor: hoverTintBg },
            "[data-mui-color-scheme='light'] &": { bgcolor: BRAND_BLUE },
            "[data-mui-color-scheme='light'] &:hover": { bgcolor: BRAND_BLUE },
          }}
        >
          <Box
            component="img"
            src="/img/opendepot_icon.svg"
            alt="OpenDepot"
            sx={{ height: "1.25rem", width: "auto", "[data-mui-color-scheme='light'] &": { display: "none" } }}
          />
          <Box
            component="img"
            src="/img/opendepot_icon_white.svg"
            alt="OpenDepot"
            sx={{ display: "none", height: "1.25rem", width: "auto", "[data-mui-color-scheme='light'] &": { display: "block" } }}
          />
        </IconButton>
      </Tooltip>
      <Divider sx={{ width: "80%", mb: 0.5 }} />
      <Tooltip title="Search" placement="right">
        <IconButton
          onClick={expandToSearch}
          aria-label="Search resources"
          sx={{ color: "text.secondary", borderRadius: "6px", "&:hover": { bgcolor: hoverTintBg } }}
        >
          <SearchIcon sx={{ fontSize: 20 }} />
        </IconButton>
      </Tooltip>
      <Tooltip title="Registry" placement="right">
        <IconButton
          component={Link}
          href="/"
          sx={{
            color: isOnHome && !currentKind ? "primary.main" : "text.secondary",
            borderRadius: "6px",
            bgcolor: isOnHome && !currentKind ? selectedBg : "transparent",
            "&:hover": { bgcolor: hoverTintBg },
          }}
        >
          <GridViewIcon sx={{ fontSize: 20 }} />
        </IconButton>
      </Tooltip>
      {REGISTRY_KIND_LINKS.map((item) => {
        const Icon = item.icon;
        const selected = isOnHome && currentKind === item.kind;
        return (
          <Tooltip key={item.kind} title={item.label} placement="right">
            <IconButton
              component={Link}
              href={`/?kind=${item.kind}`}
              aria-label={item.label}
              sx={{
                color: selected ? "primary.main" : "text.secondary",
                borderRadius: "6px",
                bgcolor: selected ? selectedBg : "transparent",
                "&:hover": { bgcolor: hoverTintBg },
              }}
            >
              <Icon sx={{ fontSize: 20 }} />
            </IconButton>
          </Tooltip>
        );
      })}
      <Tooltip title="Assembly Line" placement="right">
        <IconButton
          component={Link}
          href="/assembly"
          sx={{
            color: pathname === "/assembly" ? "primary.main" : "text.secondary",
            borderRadius: "6px",
            bgcolor: pathname === "/assembly" ? selectedBg : "transparent",
            "&:hover": { bgcolor: hoverTintBg },
          }}
        >
          <PrecisionManufacturingIcon sx={{ fontSize: 20 }} />
        </IconButton>
      </Tooltip>
      <Tooltip title="Schematics" placement="right">
        <IconButton
          component={Link}
          href="/assembly/schematics"
          aria-label="Schematics"
          sx={{
            color: pathname === "/assembly/schematics" ? "primary.main" : "text.secondary",
            borderRadius: "6px",
            bgcolor: pathname === "/assembly/schematics" ? selectedBg : "transparent",
            "&:hover": { bgcolor: hoverTintBg },
          }}
        >
          <AccountTreeOutlinedIcon sx={{ fontSize: 20 }} />
        </IconButton>
      </Tooltip>
      <Tooltip title="Depots" placement="right">
        <IconButton
          component={Link}
          href="/depots"
          sx={{
            color: pathname === "/depots" ? "primary.main" : "text.secondary",
            borderRadius: "6px",
            bgcolor: pathname === "/depots" ? selectedBg : "transparent",
            "&:hover": { bgcolor: hoverTintBg },
          }}
        >
          <WarehouseIcon sx={{ fontSize: 20 }} />
        </IconButton>
      </Tooltip>
      <Tooltip title="Stats" placement="right">
        <IconButton
          component={Link}
          href="/stats"
          sx={{
            color: pathname === "/stats" ? "primary.main" : "text.secondary",
            borderRadius: "6px",
            bgcolor: pathname === "/stats" ? selectedBg : "transparent",
            "&:hover": { bgcolor: hoverTintBg },
          }}
        >
          <BarChartIcon sx={{ fontSize: 20 }} />
        </IconButton>
      </Tooltip>
      {securityPoliciesEnabled && (
        <Tooltip title="Security Policies" placement="right">
          <IconButton
            component={Link}
            href="/security-policies"
            aria-label="Security Policies"
            sx={{
              color: pathname.startsWith("/security-policies") ? "primary.main" : "text.secondary",
              borderRadius: "6px",
              bgcolor: pathname.startsWith("/security-policies") ? selectedBg : "transparent",
              "&:hover": { bgcolor: hoverTintBg },
            }}
          >
            <PolicyOutlinedIcon sx={{ fontSize: 20 }} />
          </IconButton>
        </Tooltip>
      )}
      {securityPoliciesEnabled && (
        <Tooltip title="Needs review" placement="right">
          <IconButton
            onClick={openNeedsReview}
            aria-label="Needs review"
            sx={{
              color: needsReviewOpen ? "primary.main" : "text.secondary",
              borderRadius: "6px",
              bgcolor: needsReviewOpen ? selectedBg : "transparent",
              "&:hover": { bgcolor: hoverTintBg },
            }}
          >
            <RateReviewOutlinedIcon sx={{ fontSize: 20 }} />
          </IconButton>
        </Tooltip>
      )}
      <Divider sx={{ width: "80%", my: 0.5 }} />
      <Tooltip title="Download CLI" placement="right">
        <IconButton
          component={Link}
          href="/cli"
          aria-label="Download CLI"
          sx={{
            color: pathname.startsWith("/cli") ? "primary.main" : "text.secondary",
            borderRadius: "6px",
            bgcolor: pathname.startsWith("/cli") ? selectedBg : "transparent",
            "&:hover": { bgcolor: hoverTintBg },
          }}
        >
          <TerminalOutlinedIcon sx={{ fontSize: 20 }} />
        </IconButton>
      </Tooltip>
      <Tooltip title="Documentation" placement="right">
        <IconButton
          component="a"
          href="/docs"
          target="_blank"
          rel="noopener noreferrer"
          aria-label="Open documentation"
          sx={{ color: "text.secondary", borderRadius: "6px", "&:hover": { bgcolor: hoverTintBg } }}
        >
          <MenuBookOutlinedIcon sx={{ fontSize: 20 }} />
        </IconButton>
      </Tooltip>
      <Tooltip title="Report an issue" placement="right">
        <IconButton
          component="a"
          href="https://github.com/tonedefdev/opendepot/issues"
          target="_blank"
          rel="noopener noreferrer"
          aria-label="Report an issue"
          sx={{ color: "text.secondary", borderRadius: "6px", "&:hover": { bgcolor: hoverTintBg } }}
        >
          <BugReportOutlinedIcon sx={{ fontSize: 20 }} />
        </IconButton>
      </Tooltip>
      <Box sx={{ flex: 1 }} />
      <Divider sx={{ width: "80%", mb: 0.5 }} />
      <Tooltip title={colorModeMounted && resolvedMode === "dark" ? "Switch to light mode" : "Switch to dark mode"} placement="right">
        <IconButton
          onClick={toggleColorMode}
          aria-label="Toggle color mode"
          size="small"
          sx={{ color: "text.secondary", mb: 0.5, "&:hover": { bgcolor: hoverTintBg } }}
        >
          <DarkModeIcon sx={{ fontSize: 18, "[data-mui-color-scheme='dark'] &": { display: "none" } }} />
          <LightModeIcon sx={{ fontSize: 18, display: "none", "[data-mui-color-scheme='dark'] &": { display: "block" } }} />
        </IconButton>
      </Tooltip>
      {userInfo ? (
        <Tooltip title={userInfo.name ?? userInfo.email} placement="right">
          <IconButton
            onClick={() => updateCollapsedPreference(false)}
            aria-label="Expand sidebar to view account"
            sx={{ p: 0, borderRadius: "50%", "&:hover": { opacity: 0.85 } }}
          >
            <Avatar sx={{ width: 28, height: 28, fontSize: "0.7rem", bgcolor: "primary.main" }}>
              {avatarInitials}
            </Avatar>
          </IconButton>
        </Tooltip>
      ) : (
        <Tooltip title="Sign in" placement="right">
          <IconButton component="a" href="/login" size="small" sx={{ color: "text.secondary" }}>
            <LoginIcon sx={{ fontSize: 16 }} />
          </IconButton>
        </Tooltip>
      )}
    </Box>
  );

  if (pathname === "/login") return null;

  return (
    <>
      <NeedsReviewDrawer open={needsReviewOpen} onClose={() => setNeedsReviewOpen(false)} />
      {/* Temporary drawer for mobile */}
      <Drawer
        variant="temporary"
        open={mobileOpen}
        onClose={() => setMobileOpen(false)}
        ModalProps={{ keepMounted: true }}
        sx={{
          display: { xs: "block", sm: "none" },
          "& .MuiDrawer-paper": { width: DRAWER_WIDTH, boxSizing: "border-box" },
        }}
      >
        {drawerContent}
      </Drawer>
      {/* Permanent drawer for desktop */}
      <Drawer
        variant="permanent"
        sx={{
          display: { xs: "none", sm: "block" },
          width: collapsed ? COLLAPSED_WIDTH : DRAWER_WIDTH,
          flexShrink: 0,
          transition: "width 0.2s ease",
          "& .MuiDrawer-paper": {
            width: collapsed ? COLLAPSED_WIDTH : DRAWER_WIDTH,
            boxSizing: "border-box",
            overflowX: "hidden",
            transition: "width 0.2s ease",
          },
        }}
        open
      >
        <Box sx={{ position: "relative", height: "100%" }}>
          <Box
            ref={expandedDrawerRef}
            aria-hidden={collapsed}
            sx={{
              position: "absolute",
              inset: 0,
              width: DRAWER_WIDTH,
              opacity: collapsed ? 0 : 1,
              pointerEvents: collapsed ? "none" : "auto",
              transition: "opacity 0.14s ease",
            }}
          >
            {drawerContent}
          </Box>
          <Box
            aria-hidden={!collapsed}
            sx={{
              position: "absolute",
              inset: 0,
              width: COLLAPSED_WIDTH,
              opacity: collapsed ? 1 : 0,
              pointerEvents: collapsed ? "auto" : "none",
              transition: "opacity 0.14s ease",
            }}
          >
            {collapsedContent}
          </Box>
        </Box>
      </Drawer>
      <Snackbar
        open={logoutToastOpen}
        autoHideDuration={4000}
        onClose={() => setLogoutToastOpen(false)}
        anchorOrigin={{ vertical: "bottom", horizontal: "center" }}
      >
        <Alert severity="success" onClose={() => setLogoutToastOpen(false)} sx={{ width: "100%" }}>
          Successfully signed out
        </Alert>
      </Snackbar>
    </>
  );
}

export { DRAWER_WIDTH, COLLAPSED_WIDTH, SIDEBAR_COLLAPSED_COOKIE };
