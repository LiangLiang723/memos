import { LoaderIcon, type LucideIcon, MoreHorizontal } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { visibleToolbarCount } from "@/components/ui/toolbar-layout";

export interface ToolbarAction {
  id: string;
  label: string;
  icon: LucideIcon;
  onSelect: () => void;
  disabled?: boolean;
  loading?: boolean;
}

export function OverflowToolbar({ items, moreLabel }: { items: ToolbarAction[]; moreLabel: string }) {
  const container = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(0);

  useLayoutEffect(() => {
    const row = container.current;
    if (!row) return;

    // All buttons, including More, use the same size. The flex row gets the
    // space left over after the visibility, cancel and save controls.
    const measure = () => {
      const button = row.firstElementChild;
      if (!button) return;
      const { width, columnGap } = getComputedStyle(row);
      setVisible(visibleToolbarCount(items.length, parseFloat(width), parseFloat(getComputedStyle(button).width), parseFloat(columnGap)));
    };

    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(row);
    return () => observer.disconnect();
  }, [items.length]);

  const overflow = items.slice(visible);
  return (
    <div ref={container} className="flex min-w-8 flex-1 items-center gap-2">
      {items.slice(0, visible).map(({ id, label, icon: Icon, onSelect, disabled, loading }) => (
        <Button
          key={id}
          variant="outline"
          size="icon-sm"
          title={label}
          aria-label={label}
          disabled={disabled || loading}
          onClick={onSelect}
        >
          {loading ? <LoaderIcon className="size-4 animate-spin" /> : <Icon className="size-4" />}
        </Button>
      ))}
      {overflow.length > 0 && (
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="icon-sm" title={moreLabel} aria-label={moreLabel}>
              <MoreHorizontal className="size-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start">
            {overflow.map(({ id, label, icon: Icon, onSelect, disabled, loading }) => (
              <DropdownMenuItem key={id} onSelect={onSelect} disabled={disabled || loading}>
                {loading ? <LoaderIcon className="size-4 animate-spin" /> : <Icon className="size-4" />}
                {label}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  );
}
