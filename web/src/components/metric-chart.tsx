"use client";

import { useState, type KeyboardEvent, type PointerEvent } from "react";
import { formatTime } from "@/lib/api";

export type Sample = { time: number; value: number };

const width = 600;
const height = 120;

/**
 * Percentage over time as a single line. The x axis always covers the whole
 * period, and missing readings leave a gap instead of an invented line.
 */
export function MetricChart({ title, samples, from, to, gap }: {
  title: string;
  samples: Sample[];
  from: number;
  to: number;
  gap: number;
}) {
  const [active, setActive] = useState<number>();
  const x = (time: number) => ((time - from) / (to - from)) * width;
  const y = (value: number) => height - (value / 100) * height;
  const path = samples
    .map((s, i) => {
      const previous = samples[i - 1];
      const joined = previous && s.time - previous.time <= gap;
      // A lone reading becomes a dot: a zero-length line with round caps.
      return `${joined ? "L" : "M"}${x(s.time).toFixed(1)} ${y(s.value).toFixed(1)}${joined ? "" : "h0"}`;
    })
    .join("");

  const latest = samples.at(-1);
  const shown = active === undefined ? undefined : samples[active];

  function follow(e: PointerEvent<HTMLDivElement>) {
    const box = e.currentTarget.getBoundingClientRect();
    const time = from + ((e.clientX - box.left) / box.width) * (to - from);
    let nearest: number | undefined;
    samples.forEach((s, i) => {
      const best = nearest === undefined ? undefined : samples[nearest];
      if (!best || Math.abs(s.time - time) < Math.abs(best.time - time)) nearest = i;
    });
    setActive(nearest);
  }

  function step(e: KeyboardEvent) {
    const move = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (!move || samples.length === 0) return;
    e.preventDefault();
    setActive((i) => Math.min(samples.length - 1, Math.max(0, (i ?? samples.length) + move)));
  }

  return (
    <figure className="p-4">
      <figcaption className="mb-3 flex items-baseline justify-between gap-2 text-sm">
        <span className="font-medium">{title}</span>
        <span className="text-muted" aria-live="polite">
          {shown
            ? <><strong className="font-semibold text-ink">{shown.value.toFixed(1)}%</strong> at {formatTime(new Date(shown.time).toISOString())}</>
            : latest && `Latest ${latest.value.toFixed(1)}%`}
        </span>
      </figcaption>
      <div className="grid grid-cols-[2.5rem_1fr] gap-x-2 text-xs text-muted">
        <div className="flex h-30 flex-col justify-between text-right leading-none"><span>100%</span><span>50%</span><span>0%</span></div>
        <div
          role="img"
          tabIndex={0}
          aria-label={latest ? `${title}, latest ${latest.value.toFixed(1)} percent. Use the arrow keys to read values.` : `${title}, no data`}
          className="relative h-30"
          onPointerMove={follow}
          onPointerLeave={() => setActive(undefined)}
          onBlur={() => setActive(undefined)}
          onKeyDown={step}
        >
          <svg viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" className="size-full overflow-visible" aria-hidden>
            {[0, 50, 100].map((v) => <line key={v} x1={0} x2={width} y1={y(v)} y2={y(v)} className="stroke-line" vectorEffect="non-scaling-stroke" />)}
            {shown && <line x1={x(shown.time)} x2={x(shown.time)} y1={0} y2={height} className="stroke-muted" vectorEffect="non-scaling-stroke" />}
            <path d={path} fill="none" className="stroke-chart" strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
          </svg>
          {shown && (
            <span
              aria-hidden
              className="absolute size-2.5 -translate-1/2 rounded-full bg-chart ring-2 ring-surface"
              style={{ left: `${(x(shown.time) / width) * 100}%`, top: `${(y(shown.value) / height) * 100}%` }}
            />
          )}
          {samples.length === 0 && <p className="absolute inset-0 grid place-items-center">No data for this period</p>}
        </div>
        <span />
        <div className="mt-2 flex justify-between gap-2"><span>{formatTime(new Date(from).toISOString())}</span><span>Now</span></div>
      </div>
    </figure>
  );
}
