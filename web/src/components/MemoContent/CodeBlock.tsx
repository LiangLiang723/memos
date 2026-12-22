import copy from "copy-to-clipboard";
import { CheckIcon, CopyIcon } from "lucide-react";
import { lazy, Suspense, useEffect, useMemo, useState } from "react";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/contexts/AuthContext";
import { cn } from "@/lib/utils";
import { getThemeWithFallback, resolveTheme } from "@/utils/theme";
import type { ReactMarkdownProps } from "./markdown/types";
import { extractCodeContent, extractLanguage } from "./utils";

const MermaidBlock = lazy(() => import("./MermaidBlock").then((m) => ({ default: m.MermaidBlock })));
type Highlighter = typeof import("highlight.js").default;

interface CodeBlockProps extends ReactMarkdownProps {
  children?: React.ReactNode;
  className?: string;
}

export const CodeBlock = ({ children, className, node: _node, ...props }: CodeBlockProps) => {
  const codeElement = children as React.ReactElement;
  const codeClassName = codeElement?.props?.className || "";
  const codeContent = extractCodeContent(children);
  const language = extractLanguage(codeClassName);

  if (language === "mermaid") {
    return (
      <pre className="relative">
        <Suspense fallback={<code>{codeContent}</code>}>
          <MermaidBlock className={cn(className)} {...props}>
            {children}
          </MermaidBlock>
        </Suspense>
      </pre>
    );
  }
  return <CodeSnippet codeContent={codeContent} language={language} />;
};

function CodeSnippet({ codeContent, language }: { codeContent: string; language: string }) {
  const { userGeneralSetting } = useAuth();
  const [copied, setCopied] = useState(false);
  const [hljs, setHighlighter] = useState<Highlighter>();
  // Plain text and unlabelled fences do not need the language grammars.
  useEffect(() => {
    if (!language || language === "text" || language === "plaintext" || language === "math") return;
    let active = true;
    import("highlight.js")
      .then(({ default: highlighter }) => {
        if (active) setHighlighter(() => highlighter);
      })
      .catch(() => {}); // The original text remains usable offline.
    return () => {
      active = false;
    };
  }, [language]);

  const theme = getThemeWithFallback(userGeneralSetting?.theme);
  const resolvedTheme = resolveTheme(theme);
  const isDarkTheme = resolvedTheme.includes("dark");

  useEffect(() => {
    if (!hljs) return;
    const theme = isDarkTheme ? "dark" : "light";
    let active = true;
    const apply = async () => {
      const css = isDarkTheme
        ? await import("highlight.js/styles/github-dark-dimmed.css?inline")
        : await import("highlight.js/styles/github.css?inline");
      if (!active) return;
      const existing = document.querySelector<HTMLStyleElement>("style[data-hljs-theme]");
      if (existing?.dataset.hljsTheme === theme) return;
      const style = existing ?? document.createElement("style");
      style.textContent = css.default;
      style.dataset.hljsTheme = theme;
      if (!existing) document.head.appendChild(style);
    };
    apply().catch(() => {});
    return () => {
      active = false;
    };
  }, [hljs, isDarkTheme]);

  const highlightedCode = useMemo(() => {
    if (!hljs || !language) return;
    try {
      if (hljs.getLanguage(language)) return hljs.highlight(codeContent, { language }).value;
    } catch {
      // Fall back to React's escaped text if a grammar fails.
    }
  }, [hljs, language, codeContent]);

  const handleCopy = async () => {
    try {
      // Try native clipboard API first (requires HTTPS or localhost)
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(codeContent);
        setCopied(true);
        setTimeout(() => setCopied(false), 2000);
      } else {
        // Fallback to copy-to-clipboard library for non-secure contexts
        const success = copy(codeContent);
        if (success) {
          setCopied(true);
          setTimeout(() => setCopied(false), 2000);
        } else {
          console.error("Failed to copy code");
        }
      }
    } catch (err) {
      // If native API fails, try fallback
      console.warn("Native clipboard failed, using fallback:", err);
      const success = copy(codeContent);
      if (success) {
        setCopied(true);
        setTimeout(() => setCopied(false), 2000);
      } else {
        console.error("Failed to copy code:", err);
      }
    }
  };

  return (
    <pre className="relative my-2 rounded-lg border border-border bg-muted/20 overflow-hidden">
      {/* Header with language label and copy button */}
      <div className="flex items-center justify-between px-2 py-1 border-b border-border bg-muted/30">
        <span className="text-xs text-foreground select-none">{language || "text"}</span>
        <Button
          variant="ghost"
          size="xs"
          onClick={handleCopy}
          className={cn(
            "inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-xs",
            "transition-colors duration-200",
            "hover:bg-accent active:scale-95",
            copied ? "text-primary" : "text-muted-foreground hover:text-foreground",
          )}
          aria-label={copied ? "Copied" : "Copy code"}
          title={copied ? "Copied!" : "Copy code"}
        >
          {copied ? (
            <>
              <CheckIcon className="w-3.5 h-3.5" />
              <span>Copied</span>
            </>
          ) : (
            <>
              <CopyIcon className="w-3.5 h-3.5" />
              <span>Copy</span>
            </>
          )}
        </Button>
      </div>

      {/* Code content */}
      <div className="overflow-x-auto">
        <code
          className={cn("block px-3 py-2 text-sm leading-relaxed", `language-${language}`)}
          dangerouslySetInnerHTML={highlightedCode === undefined ? undefined : { __html: highlightedCode }}
        >
          {highlightedCode === undefined ? codeContent : undefined}
        </code>
      </div>
    </pre>
  );
}
