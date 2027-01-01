---
name: theme
description: 设计并保存声明式 JSON 界面主题（纯 CSS 令牌配色，兼容 Win7 / WebView2 109）
when: 用户输入 /theme <描述>，或要求创建、调整、美化、删除 WIN7Harness 界面主题/配色
category: 外观
tags: theme, ui, css, color
version: 1
---

# WIN7Harness 主题设计指南

目标：用声明式 JSON 主题文件为 WIN7Harness 定制配色，**零壁纸、零持续动画、零透明度叠加**，保证 Win7 / 32 位 WOW64 / `--disable-gpu` 软渲染流畅。

## 可用工具

- `theme_list`：查看内置主题（`light` / `dark` / `hc`）、当前激活主题与已保存自定义主题。
- `theme_save`：校验并保存主题到 `<DataDir>/themes/<id>.json`。
- `theme_delete`：删除已保存的自定义主题。

如果当前处于 `core` 工具档位、工具列表中暂时没有上述工具，先调用 `tool_load` 加载 `theme_list` / `theme_save`（需要删除时加载 `theme_delete`）。

## 参数与配色约束

1. **ID**：小写字母、数字、`-`、`_`，不能使用 `light` / `dark` / `hc` / `custom` / `default`。
2. **核心三色（必填，严格 `#RRGGBB`）**：
   - `bg`：主页面背景色；
   - `panel`：侧栏与卡片抬升表面色（需与 `bg` 有温和层次）；
   - `accent`：主强调色（用于选中态、按钮与高亮）。
3. **基座 `base`**：`light`、`dark` 或 `hc`（不填则按 `bg` 明度自动推导）。
4. **可选 `tokens` 覆写**（仅允许白名单 CSS 颜色变量，值限 `#RGB` / `#RRGGBB` / `#RRGGBBAA`）：
   - 表面：`--surface-page`、`--surface-raised`、`--surface-sunken`、`--surface-overlay`
   - 描边：`--border-subtle`、`--border-strong`
   - 文字：`--text-primary`、`--text-secondary`、`--text-tertiary`、`--text-on-accent`
   - 强调：`--accent`、`--accent-hover`、`--accent-soft`、`--accent-border`
   - 状态：`--status-ok`、`--status-ok-soft`、`--status-bad`、`--status-bad-soft`、`--status-warn`、`--status-warn-soft`
   - 代码高亮：`--tok-kw`、`--tok-str`、`--tok-num`、`--tok-tag`、`--tok-attr`
5. **可读性与对比度（WCAG AA）**：
   - 正文（`--text-primary` / `--text-secondary`）与 `bg`、`panel` 对比度 ≥ `4.5:1`；
   - `accent`、描边与代码高亮对背景对比度 ≥ `3:1`；
   - 注意 `--text-on-accent` 在亮强调色上应设为深色文字（如 `#111827`），避免白字发虚。
   - **禁止**引入外链、壁纸 URL、`backdrop-filter` 或动画。

## 工作流

1. 若用户要“微调现有主题”，先调用 `theme_list` 读取现有 ID 与色值，在原基础上修改并用原 ID 或新 ID 保存。
2. 生成配色后调用 `theme_save` 落盘。
3. 完成后向用户简要列出：主题名称、`id`、`base`、核心三色及主要高亮色，并提示前往 **「设置 → 外观与交互」**（或输入 `/theme`）点击 **「应用」** 启用，不擅自宣称已替用户切换主题。
