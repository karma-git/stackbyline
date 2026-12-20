import { memo, useMemo, type ReactNode } from "react";
import { Linking, ScrollView, Text, View, type TextStyle } from "react-native";
import { type Article } from "./model";
import { linkURL, markup, type Node } from "./markup";
import { useReader } from "./reader";
import { openArticle } from "./controls";
import { mono, useColors } from "./ui";

// Styles for both the server's Chroma spans and local Markdown fences.
function tokenColor(names: string) {
  for (const token of names.split(" ")) {
    if (/^(hljs-(keyword|literal|type)|k[a-z]?|nb)$/.test(token)) return "#ffa887";
    if (/^(hljs-(string|regexp)|s[a-z]?|l)$/.test(token)) return "#a3e4c3";
    if (/^(hljs-(attr|attribute|title|built_in)|n[fat])$/.test(token)) return "#90caff";
    if (/^(hljs-(number|variable)|m[a-z]?)$/.test(token)) return "#ffdc93";
    if (/^(hljs-comment|c[1a-z]?)$/.test(token)) return "#a4afc2";
  }
}

export const Prose = memo(function Prose({ item }: { item: Article }) {
  const c = useColors();
  const { feed, source } = useReader();
  const nodes = useMemo(() => markup(item), [item.html, item.body]);
  const paragraph: TextStyle = { color: c.ink, fontSize: 18, lineHeight: 29 };
  function render(node: Node, key: number, depth = 0, pre = false): ReactNode {
    if (depth > 32) return null;
    if (node.type === "text") return node.data;
    if (node.type !== "tag") return null;
    const tag = node.name;
    const nested = (code = pre) => node.children.map((n, i) => render(n, i, depth + 1, code));
    const elements = () =>
      node.children.filter((n) => n.type === "tag").map((n, i) => render(n, i, depth + 1));
    switch (tag) {
      case "h1":
      case "h2":
      case "h3":
      case "h4":
      case "h5":
      case "h6":
        return (
          <Text
            key={key}
            selectable
            accessibilityRole="header"
            style={{
              ...paragraph,
              fontSize: tag <= "h2" ? 23 : 20,
              lineHeight: 29,
              letterSpacing: -0.5,
              fontWeight: "700",
              marginTop: 10,
            }}
          >
            {nested()}
          </Text>
        );
      case "p":
        return (
          <Text key={key} selectable style={paragraph}>
            {nested()}
          </Text>
        );
      case "strong":
      case "em":
      case "del":
        return (
          <Text
            key={key}
            style={
              tag === "strong"
                ? { fontWeight: "700" }
                : tag === "em"
                  ? { fontStyle: "italic" }
                  : { textDecorationLine: "line-through" }
            }
          >
            {nested()}
          </Text>
        );
      case "a": {
        const url = linkURL(node.attribs.href ?? "", item.link ?? source.url);
        if (!url) return <Text key={key}>{nested()}</Text>;
        const local = feed?.items.find((i) => i.link === url);
        return (
          <Text
            key={key}
            accessibilityRole="link"
            style={{ color: c.brand, textDecorationLine: "underline" }}
            onPress={() => (local ? openArticle(local) : void Linking.openURL(url).catch(() => {}))}
          >
            {nested()}
          </Text>
        );
      }
      case "br":
        return "\n";
      case "img":
        return node.attribs.alt ? "[" + node.attribs.alt + "]" : "";
      case "hr":
        return <View key={key} style={{ height: 1, backgroundColor: c.border }} />;
      case "blockquote":
        return (
          <View key={key} style={{ borderLeftWidth: 3, borderColor: c.brand, paddingLeft: 14, gap: 12 }}>
            {elements()}
          </View>
        );
      case "ul":
      case "ol":
        return (
          <View key={key} style={{ gap: 10 }}>
            {node.children
              .filter((n) => n.type === "tag" && n.name === "li")
              .map((li, i) => {
                if (li.type !== "tag") return null;
                const rows: ReactNode[] = [];
                let line: ReactNode[] = [];
                function flush() {
                  if (line.length)
                    rows.push(
                      <Text key={"txt" + rows.length} style={paragraph}>
                        {line}
                      </Text>,
                    );
                  line = [];
                }
                li.children.forEach((n, j) => {
                  if (n.type === "tag" && ["ul", "ol", "p", "pre", "blockquote"].includes(n.name)) {
                    flush();
                    rows.push(render(n, j, depth + 1));
                  } else if (n.type !== "text" || n.data !== "\n") line.push(render(n, j, depth + 1));
                });
                flush();
                return (
                  <View key={i} style={{ flexDirection: "row", gap: 8 }}>
                    <Text style={{ ...paragraph, color: c.brand, fontWeight: "700" }}>
                      {tag === "ol" ? i + 1 + "." : "•"}
                    </Text>
                    <View style={{ flex: 1, gap: 6 }}>{rows}</View>
                  </View>
                );
              })}
          </View>
        );
      case "table":
        return (
          <ScrollView
            key={key}
            horizontal
            style={{ borderWidth: 1, borderRadius: 12, borderColor: c.border }}
          >
            <View>{elements()}</View>
          </ScrollView>
        );
      case "thead":
      case "tbody":
        return <View key={key}>{elements()}</View>;
      case "tr":
        return (
          <View key={key} style={{ flexDirection: "row", borderBottomWidth: 1, borderColor: c.border }}>
            {elements()}
          </View>
        );
      case "td":
      case "th":
        return (
          <Text
            key={key}
            selectable
            style={{
              color: c.ink,
              fontSize: 15,
              lineHeight: 21,
              width: 166,
              padding: 11,
              backgroundColor: tag === "th" ? c.chip : c.surface,
              fontWeight: tag === "th" ? "700" : "400",
            }}
          >
            {nested()}
          </Text>
        );
      case "pre":
        return (
          <ScrollView
            key={key}
            horizontal
            style={{ backgroundColor: "#142333", borderRadius: 13 }}
            contentContainerStyle={{ padding: 15 }}
          >
            <Text selectable style={{ fontFamily: mono, color: "#f3f6fa", fontSize: 14, lineHeight: 22 }}>
              {nested(true)}
            </Text>
          </ScrollView>
        );
      case "code":
        return (
          <Text
            key={key}
            style={pre ? {} : { fontFamily: mono, fontSize: 15, backgroundColor: c.chip, color: c.ink }}
          >
            {nested()}
          </Text>
        );
      case "span":
        return (
          <Text key={key} style={{ color: pre ? tokenColor(node.attribs.class ?? "") : undefined }}>
            {nested()}
          </Text>
        );
      default:
        return null;
    }
  }
  return (
    <View style={{ gap: 17 }}>
      {nodes.filter((n) => n.type === "tag").map((node, i) => render(node, i))}
    </View>
  );
});
