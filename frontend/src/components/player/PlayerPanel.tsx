"use client";

import { useEffect, useRef, type ReactNode } from "react";
import { AnimatePresence, motion } from "framer-motion";
import { Check, ChevronLeft, ChevronRight, X, type LucideIcon } from "lucide-react";

const round = "flex size-11 shrink-0 items-center justify-center rounded-full bg-white/10 text-white ring-1 ring-white/20 backdrop-blur-xl transition hover:bg-white/20";

export function PlayerPanel({ open, title, onClose, onBack, children }: {
  open: boolean; title: string; onClose: () => void; onBack?: () => void; children: ReactNode;
}) {
  const close = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!open) return;
    const trigger = document.activeElement;
    close.current?.focus({ preventScroll: true });
    return () => {
      if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus({ preventScroll: true });
    };
  }, [open]);

  useEffect(() => {
    if (!open) return;
    function escape(event: KeyboardEvent) {
      if (event.key !== "Escape") return;
      event.preventDefault();
      event.stopPropagation();
      onClose();
    }
    window.addEventListener("keydown", escape, true);
    return () => window.removeEventListener("keydown", escape, true);
  }, [open, onClose]);

  return (
    <AnimatePresence>
      {open && (
        <motion.div className="absolute inset-0 z-[56] cursor-default"
          initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }}
          transition={{ duration: 0.16 }} onClick={onClose}>
          <motion.section role="dialog" aria-label={title}
            initial={{ y: 14 }} animate={{ y: 0 }} exit={{ y: 14 }}
            transition={{ duration: 0.16, ease: "easeOut" }}
            onClick={e => e.stopPropagation()} onKeyDown={e => e.stopPropagation()}
            className="absolute bottom-[min(148px,24%)] right-0 flex h-[min(420px,65%)] w-full flex-col overflow-hidden rounded-3xl bg-black/70 text-base font-medium text-white shadow-2xl ring-1 ring-white/20 backdrop-blur-xl sm:bottom-[min(112px,24%)] sm:right-5 sm:w-[min(380px,94%)] md:right-8 md:text-[17px]">
            <header className="flex shrink-0 items-center gap-3 border-b border-white/10 px-4 py-2">
              {onBack && <button type="button" className={round} aria-label="Back to settings" onClick={onBack}><ChevronLeft /></button>}
              <h3 className="flex-1 font-semibold">{title}</h3>
              <button type="button" ref={close} className={round} aria-label="Close panel" onClick={onClose}><X /></button>
            </header>
            <div key={title} className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-3 [scrollbar-width:thin]">
              {children}
            </div>
          </motion.section>
        </motion.div>
      )}
    </AnimatePresence>
  );
}

export function PanelRow({ icon: Icon, label, value, checked, toggle, onClick }: {
  icon: LucideIcon; label: string; value?: string; checked?: boolean; toggle?: boolean; onClick?: () => void;
}) {
  return (
    <button type="button" disabled={!onClick} onClick={onClick} role={toggle ? "switch" : undefined}
      aria-checked={toggle ? checked : undefined} aria-pressed={toggle ? undefined : checked}
      className="flex min-h-11 w-full items-center gap-3 rounded-full px-3 py-2 text-left transition enabled:hover:bg-white/20 aria-pressed:bg-white/10">
      <Icon className="size-5 shrink-0" />
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {value && <span className="max-w-[40%] truncate text-sm text-white/75">{value}</span>}
      {toggle ? (
        <span className={`flex h-6 w-11 items-center rounded-full p-1 ring-1 ring-white/20 ${checked ? "bg-white" : "bg-white/10"}`}>
          <span className={`size-4 rounded-full transition-transform ${checked ? "translate-x-5 bg-black" : "bg-white"}`} />
        </span>
      ) : checked === undefined ? <ChevronRight className="size-5" /> : checked && <Check className="size-5" />}
    </button>
  );
}
