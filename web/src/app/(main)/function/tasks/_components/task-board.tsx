"use client";

import * as React from "react";

import Link from "next/link";

import { BugIcon, CalendarIcon, PencilIcon, PinIcon, SearchIcon, Settings2Icon } from "lucide-react";

import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Progress } from "@/components/ui/progress";
import { Spinner } from "@/components/ui/spinner";
import { api } from "@/lib/api";
import { statusMeta } from "@/lib/status";
import type { Task } from "@/lib/types";
import { cn } from "@/lib/utils";

function CardTitleEditor({ task, onRename }: { task: Task; onRename: (task: Task, name: string) => Promise<void> }) {
  const [editing, setEditing] = React.useState(false);
  const [name, setName] = React.useState(task.name ?? "");
  const [saving, setSaving] = React.useState(false);
  const inputRef = React.useRef<HTMLInputElement>(null);
  const cancelOnBlurRef = React.useRef(false);

  React.useEffect(() => {
    if (!editing) setName(task.name ?? "");
  }, [editing, task.name]);

  async function finishEditing() {
    if (cancelOnBlurRef.current) {
      cancelOnBlurRef.current = false;
      setName(task.name ?? "");
      setEditing(false);
      return;
    }
    const next = name.trim();
    if (!next || next === task.name?.trim()) {
      setName(task.name ?? "");
      setEditing(false);
      return;
    }
    setSaving(true);
    try {
      await onRename(task, next);
      setEditing(false);
    } catch {
      requestAnimationFrame(() => inputRef.current?.focus());
    } finally {
      setSaving(false);
    }
  }

  if (editing) {
    return (
      <div className="flex min-w-0 items-center gap-1">
        <Input
          ref={inputRef}
          value={name}
          maxLength={200}
          autoFocus
          disabled={saving}
          aria-label={`Task #${task.id} name`}
          className="h-7 min-w-0 flex-1 px-2 font-semibold text-base"
          onFocus={(event) => event.currentTarget.select()}
          onClick={(event) => event.preventDefault()}
          onChange={(event) => setName(event.target.value)}
          onBlur={() => void finishEditing()}
          onKeyDown={(event) => {
            event.stopPropagation();
            if (event.key === "Enter") {
              event.preventDefault();
              event.currentTarget.blur();
            } else if (event.key === "Escape") {
              event.preventDefault();
              cancelOnBlurRef.current = true;
              event.currentTarget.blur();
            }
          }}
        />
        {saving && <Spinner className="shrink-0" />}
      </div>
    );
  }

  return (
    <div className="flex min-w-0 items-center gap-1">
      <div className="line-clamp-2 min-w-0 flex-1 font-semibold text-base leading-snug">
        {task.name?.trim() ? task.name : <span className="text-muted-foreground">Untitled</span>}
      </div>
      <Button
        type="button"
        variant="ghost"
        size="icon-xs"
        className="shrink-0 opacity-100 transition-opacity [@media(hover:hover)]:opacity-0 [@media(hover:hover)]:group-hover:opacity-100"
        aria-label={`Rename task #${task.id}`}
        title="Rename"
        onClick={(event) => {
          event.preventDefault();
          event.stopPropagation();
          setName(task.name ?? "");
          setEditing(true);
        }}
      >
        <PencilIcon />
      </Button>
    </div>
  );
}

// Card overview of tasks; bulk actions, categories and archives live in the manage view.

function fmtDate(unix?: number): string {
  if (!unix) return "—";
  return new Date(unix * 1000).toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" });
}

function TaskCard({
  task,
  bugs,
  onRename,
}: {
  task: Task;
  bugs: number;
  onRename: (task: Task, name: string) => Promise<void>;
}) {
  const total = task.goals_total ?? 0;
  const met = task.goals_met ?? 0;
  return (
    <Link href={`/function/tasks/detail?id=${task.id}`} className="group min-w-0">
      <Card className="h-full gap-3 rounded-lg px-4 transition-colors group-hover:bg-card-hover group-hover:ring-primary/60">
        <div className="flex items-center gap-2">
          <StatusBadge domain="task" value={task.status} dot />
          {task.pinned && <PinIcon className="size-3.5 text-primary" aria-label="Pinned" />}
          <span className="ml-auto text-muted-foreground text-xs">#{task.id}</span>
        </div>
        <div className="min-w-0">
          <CardTitleEditor task={task} onRename={onRename} />
          <p className="mt-1 line-clamp-2 min-h-8 text-muted-foreground text-xs">{task.goal}</p>
        </div>
        <div className="mt-auto flex items-center gap-3">
          <Progress value={total ? (met / total) * 100 : 0} className="h-1.5 flex-1" />
          <span className="shrink-0 text-muted-foreground text-xs tabular-nums">
            {met}/{total} goals
          </span>
        </div>
        <div className="flex items-center justify-between border-t pt-3 text-muted-foreground text-xs">
          <span className="flex items-center gap-1.5">
            <CalendarIcon className="size-3.5" />
            {fmtDate(task.created_unix)}
          </span>
          <span className={cn("flex items-center gap-1.5", bugs > 0 && "font-medium text-red-400")}>
            <BugIcon className="size-3.5" />
            {bugs} {bugs === 1 ? "bug" : "bugs"}
          </span>
        </div>
      </Card>
    </Link>
  );
}

export function TaskBoard({
  tasks,
  createButton,
  onManage,
  onRename,
}: {
  tasks: Task[];
  createButton: React.ReactNode;
  onManage: () => void;
  onRename: (task: Task, name: string) => Promise<void>;
}) {
  const [search, setSearch] = React.useState("");
  const [status, setStatus] = React.useState("all");
  const [bugsByTask, setBugsByTask] = React.useState<Record<string, number>>({});

  React.useEffect(() => {
    api
      .findingStats()
      .then((stats) => setBugsByTask(Object.fromEntries(stats.tasks.map((t) => [String(t.id), t.count]))))
      .catch(() => {
        // Bug counts are supplementary; the cards still work without them.
      });
  }, []);

  const counts = new Map<string, number>();
  for (const t of tasks) counts.set(t.status, (counts.get(t.status) ?? 0) + 1);
  const chips = [
    { value: "all", label: "All", count: tasks.length },
    ...[...counts].map(([value, count]) => ({ value, label: statusMeta("task", value).label, count })),
  ];

  const text = search.trim().toLowerCase();
  const rows = tasks
    .filter((t) => status === "all" || t.status === status)
    .filter((t) => `#${t.id} ${t.name ?? ""} ${t.description} ${t.goal}`.toLowerCase().includes(text))
    .sort(
      (a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)) || (b.created_unix ?? 0) - (a.created_unix ?? 0),
    );

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative w-full sm:w-80">
          <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            type="search"
            aria-label="Search tasks"
            placeholder="Search tasks..."
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="pl-8"
          />
        </div>
        <div className="ml-auto flex gap-2">
          <Button variant="outline" size="sm" onClick={onManage}>
            <Settings2Icon data-icon="inline-start" />
            Manage
          </Button>
          {createButton}
        </div>
      </div>

      <div className="flex flex-wrap gap-2">
        {chips.map((chip) => (
          <button
            type="button"
            key={chip.value}
            onClick={() => setStatus(chip.value)}
            aria-pressed={status === chip.value}
            className={cn(
              "rounded-full border px-3.5 py-1 text-xs",
              status === chip.value ? "border-primary bg-primary/10 text-primary" : "border-transparent bg-card",
            )}
          >
            {chip.label} <span className="tabular-nums opacity-70">{chip.count}</span>
          </button>
        ))}
      </div>

      {rows.length === 0 ? (
        <div className="rounded-lg border border-dashed py-20 text-center text-muted-foreground text-sm">
          {tasks.length === 0 ? "No tasks yet. Click New Task to begin." : "No matching tasks."}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 2xl:grid-cols-3">
          {rows.map((task) => (
            <TaskCard key={task.id} task={task} bugs={bugsByTask[task.id] ?? 0} onRename={onRename} />
          ))}
        </div>
      )}
    </div>
  );
}
