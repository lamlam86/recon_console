"use client";

import * as React from "react";

import Link from "next/link";

import { ArrowUpIcon, BugIcon, CircleCheckIcon, TargetIcon, ZapIcon } from "lucide-react";
import { Bar, BarChart, CartesianGrid, Line, LineChart, Pie, PieChart, XAxis, YAxis } from "recharts";

import { StatusBadge } from "@/components/status-badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { type ChartConfig, ChartContainer, ChartTooltip, ChartTooltipContent } from "@/components/ui/chart";
import { Input } from "@/components/ui/input";
import { Progress } from "@/components/ui/progress";
import { api } from "@/lib/api";
import type { ConvTokenSummary, FindingStats, Task } from "@/lib/types";
import { cn } from "@/lib/utils";

// Layout follows the security-dashboard template: stat cards, chart grid, filterable table.

const tokenConfig = {
  input: { label: "Input", color: "#426cff" },
  output: { label: "Output", color: "#d946a8" },
  cacheRead: { label: "Cache read", color: "#8b5cf6" },
} satisfies ChartConfig;

const assetConfig = { count: { label: "Nodes", color: "#426cff" } } satisfies ChartConfig;

const ASSET_TYPE_LABELS: Record<string, string> = {
  root_domain: "Root domain",
  ip: "IP",
  subdomain: "Subdomain",
  app: "Application",
  service: "Service",
  endpoint: "Endpoint",
};

const CARD = "rounded-lg transition-colors hover:bg-card-hover";
const DAY = 24 * 60 * 60;

function fmtTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

function fmtDate(unix?: number): string {
  if (!unix) return "—";
  const d = new Date(unix * 1000);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function StatCard({
  title,
  value,
  change,
  description,
  icon: Icon,
  iconClass,
  alert,
}: {
  title: string;
  value: React.ReactNode;
  change?: string;
  description: string;
  icon: React.ElementType;
  iconClass: string;
  alert?: boolean;
}) {
  return (
    <Card className={cn(CARD, "gap-2", alert && "animate-heartbeat")}>
      <CardHeader>
        <div className="flex items-center justify-between">
          <CardTitle className="font-medium text-sm">{title}</CardTitle>
          <Icon className={cn("size-5", iconClass)} />
        </div>
      </CardHeader>
      <CardContent>
        <div className="font-bold text-2xl tabular-nums">{value}</div>
        <div className="flex items-center gap-2 pt-1 text-xs">
          {change && (
            <span className="flex items-center gap-1 font-medium text-emerald-500">
              <ArrowUpIcon className="size-3.5" />
              {change}
            </span>
          )}
          <span className="text-muted-foreground">{description}</span>
        </div>
      </CardContent>
    </Card>
  );
}

function Widget({
  title,
  description,
  className,
  children,
}: {
  title: string;
  description: string;
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <Card className={cn(CARD, className)}>
      <CardHeader>
        <CardTitle className="font-semibold text-xl tracking-tight">{title}</CardTitle>
        <CardDescription className="text-xs">{description}</CardDescription>
      </CardHeader>
      <CardContent>{children}</CardContent>
    </Card>
  );
}

function Empty() {
  return <div className="flex h-[260px] items-center justify-center text-muted-foreground text-xs">No data yet</div>;
}

function Legend({ items }: { items: { name: string; color: string; value?: string }[] }) {
  return (
    <div className="mt-2 flex flex-wrap justify-center gap-x-4 gap-y-1 text-xs">
      {items.map((item) => (
        <span key={item.name} className="flex items-center gap-1.5">
          <span className="size-2.5 rounded-sm" style={{ background: item.color }} />
          {item.name}
          {item.value && <strong className="tabular-nums">{item.value}</strong>}
        </span>
      ))}
    </div>
  );
}

export default function DashboardPage() {
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [stats, setStats] = React.useState<FindingStats | null>(null);
  const [convTokens, setConvTokens] = React.useState<ConvTokenSummary[]>([]);
  const [assetCounts, setAssetCounts] = React.useState<Record<string, number>>({});
  const [query, setQuery] = React.useState("");
  const [status, setStatus] = React.useState("all");

  React.useEffect(() => {
    let alive = true;
    let loading = false;
    const load = async () => {
      if (loading) return;
      loading = true;
      try {
        const [taskList, nextStats, conversations, counts] = await Promise.all([
          api.tasks(),
          api.findingStats(),
          api.conversationTokens(),
          api.assetCounts(),
        ]);
        if (!alive) return;
        setTasks(taskList.tasks);
        setStats(nextStats);
        setConvTokens(conversations);
        setAssetCounts(counts ?? {});
      } catch {
        // Keep the previous data and retry on the next interval.
      } finally {
        loading = false;
      }
    };
    void load();
    const timer = setInterval(load, 10_000);
    return () => {
      alive = false;
      clearInterval(timer);
    };
  }, []);

  // Token usage grouped by the date each task or conversation was created.
  const daily = React.useMemo(() => {
    const days = new Map<string, { input: number; output: number; cacheRead: number }>();
    const add = (createdAt: string, input: number, output: number, cacheRead: number) => {
      const date = createdAt.slice(0, 10);
      const prev = days.get(date) ?? { input: 0, output: 0, cacheRead: 0 };
      days.set(date, {
        input: prev.input + input,
        output: prev.output + output,
        cacheRead: prev.cacheRead + cacheRead,
      });
    };
    for (const t of tasks) {
      add(t.created_at, t.tokens?.input_tokens ?? 0, t.tokens?.output_tokens ?? 0, t.tokens?.cache_read_tokens ?? 0);
    }
    for (const c of convTokens) add(c.created_at, c.input_tokens, c.output_tokens, c.cache_read_tokens);
    return [...days.entries()]
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([date, v]) => ({ date: date.slice(5), ...v }));
  }, [tasks, convTokens]);

  const totals = daily.reduce(
    (sum, d) => ({
      input: sum.input + d.input,
      output: sum.output + d.output,
      cacheRead: sum.cacheRead + d.cacheRead,
    }),
    { input: 0, output: 0, cacheRead: 0 },
  );
  const totalTokens = totals.input + totals.output;
  // Input already includes cached tokens, so split it to keep the slices separate.
  const composition = [
    { name: "Uncached input", value: Math.max(totals.input - totals.cacheRead, 0), fill: tokenConfig.input.color },
    { name: "Cache read", value: totals.cacheRead, fill: tokenConfig.cacheRead.color },
    { name: "Output", value: totals.output, fill: tokenConfig.output.color },
  ];

  const assets = Object.entries(assetCounts)
    .filter(([, n]) => n > 0)
    .sort(([, a], [, b]) => b - a)
    .map(([type, count]) => ({ type: ASSET_TYPE_LABELS[type] ?? type, count }));

  const goalsTotal = tasks.reduce((sum, t) => sum + (t.goals_total ?? 0), 0);
  const goalsMet = tasks.reduce((sum, t) => sum + (t.goals_met ?? 0), 0);
  const goalPct = goalsTotal > 0 ? Math.round((goalsMet / goalsTotal) * 100) : 0;
  const recentCount = tasks.filter((t) => (t.created_unix ?? 0) > Date.now() / 1000 - 30 * DAY).length;
  const running = tasks.filter((t) => t.status === "running").length;
  const bugs = stats?.total ?? 0;

  const statuses = [...new Set(tasks.map((t) => t.status))];
  const rows = tasks
    .filter((t) => status === "all" || t.status === status)
    .filter((t) => `${t.id} ${t.name ?? ""} ${t.description}`.toLowerCase().includes(query.trim().toLowerCase()))
    .sort((a, b) => (b.created_unix ?? 0) - (a.created_unix ?? 0))
    .slice(0, 10);

  const tokenTooltip = (
    <ChartTooltip
      content={
        <ChartTooltipContent
          formatter={(value, name) => (
            <div className="flex w-full items-center justify-between gap-4">
              <span>{(tokenConfig as Record<string, { label: string }>)[String(name)]?.label ?? String(name)}</span>
              <span className="font-mono tabular-nums">{fmtTokens(Number(value))}</span>
            </div>
          )}
        />
      }
    />
  );
  const tokenLegend = Object.values(tokenConfig).map((c) => ({ name: c.label, color: c.color }));

  return (
    <div className="grid grid-cols-1 gap-4 pb-6 md:grid-cols-2 xl:grid-cols-4">
      <StatCard
        title="Total Tasks"
        value={tasks.length}
        change={recentCount > 0 ? `+${recentCount}` : undefined}
        description="Last 30 days"
        icon={TargetIcon}
        iconClass="text-yellow-500"
      />
      <StatCard
        title="Bugs"
        value={bugs}
        description={`${stats?.high ?? 0} high · ${stats?.medium ?? 0} medium · ${stats?.low ?? 0} low`}
        icon={BugIcon}
        iconClass="text-red-500"
        alert={(stats?.critical ?? 0) + (stats?.high ?? 0) > 0}
      />
      <StatCard
        title="Goals Met"
        value={`${goalPct}%`}
        description={`${goalsMet} of ${goalsTotal} goals · ${running} running`}
        icon={CircleCheckIcon}
        iconClass="text-green-500"
      />
      <StatCard
        title="LLM Tokens"
        value={fmtTokens(totalTokens)}
        description="Input + output, all time"
        icon={ZapIcon}
        iconClass="text-blue-500"
      />

      <Widget title="Token Trends" description="Input and output tokens over time" className="md:col-span-2">
        {daily.length === 0 ? (
          <Empty />
        ) : (
          <>
            <ChartContainer config={tokenConfig} className="h-[260px] w-full">
              <LineChart data={daily} margin={{ top: 5, right: 10, left: 0, bottom: 0 }}>
                <XAxis dataKey="date" tickLine={false} axisLine={false} />
                <YAxis tickLine={false} axisLine={false} width={60} tickFormatter={(v) => fmtTokens(Number(v))} />
                {tokenTooltip}
                <Line type="monotone" dataKey="input" stroke="var(--color-input)" strokeWidth={2} dot={false} />
                <Line type="monotone" dataKey="output" stroke="var(--color-output)" strokeWidth={2} dot={false} />
              </LineChart>
            </ChartContainer>
            <Legend items={tokenLegend.slice(0, 2)} />
          </>
        )}
      </Widget>

      <Widget title="Asset Distribution" description="Discovered nodes by type" className="md:col-span-2">
        {assets.length === 0 ? (
          <Empty />
        ) : (
          <ChartContainer config={assetConfig} className="h-[284px] w-full">
            <BarChart data={assets}>
              <XAxis dataKey="type" tickLine={false} axisLine={false} interval={0} tick={{ fontSize: 10 }} />
              <YAxis tickLine={false} axisLine={false} width={40} />
              <ChartTooltip content={<ChartTooltipContent />} />
              <Bar dataKey="count" fill="var(--color-count)" radius={[4, 4, 0, 0]} maxBarSize={48} />
            </BarChart>
          </ChartContainer>
        )}
      </Widget>

      <Widget title="Daily Usage" description="Tokens by task creation date" className="md:col-span-2">
        {daily.length === 0 ? (
          <Empty />
        ) : (
          <>
            <ChartContainer config={tokenConfig} className="h-[260px] w-full">
              <BarChart data={daily}>
                <CartesianGrid vertical={false} />
                <XAxis dataKey="date" tickLine={false} axisLine={false} />
                <YAxis tickLine={false} axisLine={false} width={60} tickFormatter={(v) => fmtTokens(Number(v))} />
                {tokenTooltip}
                <Bar dataKey="input" stackId="tokens" fill="var(--color-input)" maxBarSize={48} />
                <Bar dataKey="output" stackId="tokens" fill="var(--color-output)" maxBarSize={48} />
                <Bar
                  dataKey="cacheRead"
                  stackId="tokens"
                  fill="var(--color-cacheRead)"
                  maxBarSize={48}
                  radius={[4, 4, 0, 0]}
                />
              </BarChart>
            </ChartContainer>
            <Legend items={tokenLegend} />
          </>
        )}
      </Widget>

      <Widget title="Token Mix" description="Share by type">
        {totalTokens === 0 ? (
          <Empty />
        ) : (
          <>
            <ChartContainer config={{}} className="h-[220px] w-full">
              <PieChart>
                <ChartTooltip content={<ChartTooltipContent nameKey="name" hideLabel />} />
                <Pie
                  data={composition}
                  dataKey="value"
                  nameKey="name"
                  innerRadius={55}
                  outerRadius={85}
                  stroke="none"
                />
              </PieChart>
            </ChartContainer>
            <Legend items={composition.map((c) => ({ name: c.name, color: c.fill, value: fmtTokens(c.value) }))} />
          </>
        )}
      </Widget>

      <Widget title="Goal Score" description="Completion across tasks">
        <div className="relative">
          <ChartContainer config={{}} className="h-[220px] w-full">
            <PieChart>
              <Pie
                data={[
                  { name: "met", value: goalPct, fill: "#426cff" },
                  { name: "remaining", value: 100 - goalPct, fill: "#3d3d3d" },
                ]}
                dataKey="value"
                startAngle={180}
                endAngle={0}
                cy="70%"
                innerRadius={70}
                outerRadius={100}
                stroke="none"
              />
            </PieChart>
          </ChartContainer>
          <div className="absolute inset-x-0 top-[52%] text-center">
            <div className="font-bold text-3xl tabular-nums">{goalPct}%</div>
            <div className="text-muted-foreground text-xs">
              {goalsMet}/{goalsTotal} goals
            </div>
          </div>
        </div>
      </Widget>

      <Widget
        title="Reconnaissance Tasks"
        description="Search and filter your latest tasks"
        className="md:col-span-2 xl:col-span-4"
      >
        <div className="mb-4 flex flex-wrap items-center gap-2">
          <Input
            type="search"
            aria-label="Search tasks"
            placeholder="Search tasks..."
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="max-w-sm"
          />
          <select
            aria-label="Filter by status"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
            className="h-8 rounded-md border bg-background px-2 text-sm"
          >
            <option value="all">All Statuses</option>
            {statuses.map((s) => (
              <option key={s} value={s}>
                {s}
              </option>
            ))}
          </select>
          <Link href="/function/tasks" className="ml-auto text-primary text-sm hover:underline">
            View all
          </Link>
        </div>
        <div className="overflow-x-auto rounded-md border">
          <table className="w-full border-collapse text-sm">
            <thead>
              <tr className="border-b text-left text-muted-foreground">
                {["ID", "Created", "Task", "Goals", "Status"].map((h) => (
                  <th key={h} className="px-4 py-3 font-medium">
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.length === 0 ? (
                <tr>
                  <td colSpan={5} className="px-4 py-6 text-center text-muted-foreground">
                    No matching tasks
                  </td>
                </tr>
              ) : (
                rows.map((t) => (
                  <tr key={t.id} className="border-b transition-colors last:border-0 hover:bg-muted/40">
                    <td className="px-4 py-3 font-medium">#{t.id}</td>
                    <td className="whitespace-nowrap px-4 py-3 tabular-nums">{fmtDate(t.created_unix)}</td>
                    <td className="max-w-md px-4 py-3">
                      <Link href={`/function/tasks/detail?id=${t.id}`} className="block truncate hover:underline">
                        {t.name || t.description}
                      </Link>
                    </td>
                    <td className="px-4 py-3">
                      <div className="flex items-center gap-2">
                        <Progress
                          value={t.goals_total ? ((t.goals_met ?? 0) / t.goals_total) * 100 : 0}
                          className="h-1.5 w-20"
                        />
                        <span className="text-muted-foreground text-xs tabular-nums">
                          {t.goals_met ?? 0}/{t.goals_total ?? 0}
                        </span>
                      </div>
                    </td>
                    <td className="px-4 py-3">
                      <StatusBadge domain="task" value={t.status} dot />
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </Widget>
    </div>
  );
}
