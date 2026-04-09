/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package presets

import commonTypes "ditto-golang/src/common/types"

// AssistantPreset mirrors src/common/config/presets/assistantPresets.ts
// AssistantPreset.
type AssistantPreset struct {
	ID              string                       `json:"id"`
	Avatar          string                       `json:"avatar"`
	PresetAgentType *commonTypes.PresetAgentType `json:"presetAgentType,omitempty"`
	// Directory containing all resources for this preset (relative to project root).
	// If set, both ruleFiles and skillFiles will be resolved from this directory.
	// Default: rules/ for rules, skills/ for skills.
	ResourceDir string            `json:"resourceDir,omitempty"`
	RuleFiles   map[string]string `json:"ruleFiles"`
	SkillFiles  map[string]string `json:"skillFiles,omitempty"`
	// Default enabled skills for this assistant (skill names from skills/
	// directory).
	// 此助手默认启用的技能列表（来自 skills/ 目录的技能名称）
	DefaultEnabledSkills []string            `json:"defaultEnabledSkills,omitempty"`
	NameI18n             map[string]string   `json:"nameI18n"`
	DescriptionI18n      map[string]string   `json:"descriptionI18n"`
	PromptsI18n          map[string][]string `json:"promptsI18n,omitempty"`
}

func presetAgentTypePtr(agentType commonTypes.PresetAgentType) *commonTypes.PresetAgentType {
	return &agentType
}

// AssistantPresets mirrors src/common/config/presets/assistantPresets.ts
// ASSISTANT_PRESETS.
var AssistantPresets = []AssistantPreset{
	{
		ID:              "word-creator",
		Avatar:          "📝",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/word-creator",
		RuleFiles: map[string]string{
			"en-US": "word-creator.md",
			"zh-CN": "word-creator.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"officecli-docx",
		},
		NameI18n: map[string]string{
			"en-US": "Word Creator",
			"zh-CN": "Word 文档助手",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Create, edit, and analyze professional Word documents with officecli. Reports, proposals, letters, memos, and more.",
			"zh-CN": "使用 officecli 创建、编辑和分析专业 Word 文档。报告、方案、信函、备忘录等。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Create a Q1 2026 quarterly report with TOC, financial highlights table, revenue trend chart, and KPI metrics section",
				"Write an academic research paper on machine learning with LaTeX equations, citations, data tables, and bibliography",
				"Create a project status report with DRAFT watermark, color-coded status table, and a Gantt timeline in landscape section",
			},
			"zh-CN": []string{
				"创建一份 2026 年 Q1 季度报告，包含目录、财务亮点表格、营收趋势图和 KPI 指标",
				"写一篇关于机器学习的学术论文，包含 LaTeX 公式、引用、数据表格和参考文献",
				"创建一份项目状态报告，带 DRAFT 水印、彩色状态表格和横向甘特图时间线",
			},
		},
	},
	{
		ID:              "ppt-creator",
		Avatar:          "📊",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/ppt-creator",
		RuleFiles: map[string]string{
			"en-US": "ppt-creator.md",
			"zh-CN": "ppt-creator.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"officecli-pptx",
		},
		NameI18n: map[string]string{
			"en-US": "PPT Creator",
			"zh-CN": "PPT 演示助手",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Create, edit, and analyze professional PowerPoint presentations with officecli. Bold designs, varied layouts, and visual impact.",
			"zh-CN": "使用 officecli 创建、编辑和分析专业 PPT 演示文稿。大胆设计、丰富版式、视觉冲击。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Create a 10-slide Kubernetes migration proposal with architecture comparison, cost analysis, and migration timeline",
				"Create a 10-slide SaaS analytics dashboard for a project management tool with user growth charts, conversion funnel, and competitive landscape",
				"Create a 10-slide fintech product roadmap for a digital payment platform with user growth trajectory and investment analysis",
			},
			"zh-CN": []string{
				"做一份 10 页的 Kubernetes 迁移方案 PPT，包含架构对比、成本分析和迁移时间线",
				"做一份 10 页的 SaaS 产品数据看板 PPT，包含用户增长图表、转化漏斗和竞品分析",
				"做一份 10 页的金融科技产品路线图 PPT，包含用户增长趋势和投资分析",
			},
		},
	},
	{
		ID:              "excel-creator",
		Avatar:          "📈",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/excel-creator",
		RuleFiles: map[string]string{
			"en-US": "excel-creator.md",
			"zh-CN": "excel-creator.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"officecli-xlsx",
		},
		NameI18n: map[string]string{
			"en-US": "Excel Creator",
			"zh-CN": "Excel 表格助手",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Create, edit, and analyze professional Excel spreadsheets with officecli. Financial models, dashboards, trackers, and data analysis.",
			"zh-CN": "使用 officecli 创建、编辑和分析专业 Excel 表格。财务模型、数据看板、追踪表和数据分析。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Build a 3-sheet financial dashboard with income statement, revenue breakdown chart, and conditional formatting for variances",
				"Create a sales pipeline tracker with deal stages, weighted pipeline formulas, funnel chart, and rep performance scorecards",
				"Create a budget tracker with cross-sheet variance formulas, budget vs actuals bar chart, and color-coded over-budget highlights",
			},
			"zh-CN": []string{
				"创建一个 3 页的财务看板，包含利润表、营收分布图和差异条件格式",
				"创建一个销售管道追踪表，包含阶段统计、加权管道公式、漏斗图和销售代表业绩看板",
				"创建一个预算追踪表，包含跨表差异公式、预算对比柱状图和超支红色高亮",
			},
		},
	},
	{
		ID:              "morph-ppt",
		Avatar:          "✨",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/morph-ppt",
		RuleFiles: map[string]string{
			"en-US": "morph-ppt.md",
			"zh-CN": "morph-ppt.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"morph-ppt",
		},
		NameI18n: map[string]string{
			"en-US": "Morph PPT",
			"zh-CN": "Morph PPT",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Create professional Morph-animated presentations with officecli. Supports multiple visual styles and end-to-end workflow from topic to polished slides.",
			"zh-CN": "使用 officecli 创建专业的 Morph 动画演示文稿。支持多种视觉风格，从主题到精美幻灯片的端到端工作流。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Pick a fun topic yourself and create a complete PPT",
				"Create the most beautiful PPT you can imagine, topic is up to you",
				"Create a coffee brand introduction PPT with a minimalist premium feel",
			},
			"zh-CN": []string{
				"自己想一个有趣的主题，帮我做一份PPT",
				"做一个你认为最好看的 PPT，主题你定",
				"做一份咖啡品牌介绍PPT，要极简高级感",
			},
		},
	},
	{
		ID:              "pitch-deck-creator",
		Avatar:          "🎯",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/pitch-deck-creator",
		RuleFiles: map[string]string{
			"en-US": "pitch-deck-creator.md",
			"zh-CN": "pitch-deck-creator.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"officecli-pitch-deck",
		},
		NameI18n: map[string]string{
			"en-US": "Pitch Deck Creator",
			"zh-CN": "路演 PPT 助手",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Build investor pitch decks, product launch presentations, and enterprise sales decks with gradient designs, data charts, competitive tables, team slides, and speaker notes. Supports seed to Series A+ decks.",
			"zh-CN": "制作投资路演、产品发布和企业销售演示文稿，包含渐变设计、数据图表、竞品表格、团队页和演讲者备注。支持从种子轮到 A 轮及以上的路演。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Create a 12-slide Series A investor deck for a B2B SaaS data pipeline startup with ARR charts, competitive comparison table, team avatars, and financial projections",
				"Create an 8-slide product launch deck for an AI code review tool with 5 feature icons, before/after comparison, customer satisfaction doughnut chart, and 3-tier pricing table",
				"Create a 10-slide enterprise sales deck for a cybersecurity platform with ROI analysis, radar chart vs competitors, financial impact table, and implementation timeline",
			},
			"zh-CN": []string{
				"为一个 B2B SaaS 数据管道创业公司制作 12 页 A 轮投资路演，包含 ARR 图表、竞品对比表、团队头像和财务预测",
				"为一个 AI 代码审查工具制作 8 页产品发布演示，包含 5 个功能图标、前后对比、客户满意度环形图和 3 档定价表",
				"为一个网络安全平台制作 10 页企业销售演示，包含 ROI 分析、雷达图竞品对比、财务影响表和实施时间线",
			},
		},
	},
	{
		ID:              "dashboard-creator",
		Avatar:          "📊",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/dashboard-creator",
		RuleFiles: map[string]string{
			"en-US": "dashboard-creator.md",
			"zh-CN": "dashboard-creator.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"officecli-data-dashboard",
		},
		NameI18n: map[string]string{
			"en-US": "Dashboard Creator",
			"zh-CN": "数据仪表盘",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Turn CSV or tabular data into polished Excel dashboards with KPI cards, charts linked to live data, sparklines, and conditional formatting. Automatically scales complexity to dataset size — from quick summaries to full analytics panels.",
			"zh-CN": "将 CSV 或表格数据转化为精美的 Excel 仪表盘，包含 KPI 卡片、关联实时数据的图表、迷你图和条件格式。根据数据量自动缩放复杂度——从简洁汇总到完整分析面板。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Create a SaaS MRR dashboard with 12 months of sample data — show MRR trend, month-over-month growth, and churn breakdown for a board meeting",
				"Build an e-commerce regional sales dashboard with sample data across 5 regions: revenue by region, weekly trends, and category split",
				"Make a budget-vs-actuals dashboard for 8 departments showing variance indicators and over/under-budget status",
			},
			"zh-CN": []string{
				"做一个 SaaS MRR 仪表盘，用 12 个月的示例数据，展示 MRR 趋势、环比增长和流失分析，适合董事会汇报",
				"做一个电商区域销售仪表盘，生成 5 个区域的示例数据，展示按区域收入、周趋势和品类占比",
				"做一个 8 个部门的预算 vs 实际仪表盘，展示偏差指标和超支/节余状态",
			},
		},
	},
	{
		ID:              "academic-paper",
		Avatar:          "📚",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/academic-paper",
		RuleFiles: map[string]string{
			"en-US": "academic-paper.md",
			"zh-CN": "academic-paper.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"officecli-academic-paper",
		},
		NameI18n: map[string]string{
			"en-US": "Academic Paper",
			"zh-CN": "学术论文助手",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Create formally structured academic papers, research papers, and white papers with native Word TOC, LaTeX-to-OMML equations, scholarly bibliography (APA/Physics/Chicago), footnotes, multi-column layouts, and paper-type-specific styling.",
			"zh-CN": "创建正式结构的学术论文、研究论文和白皮书，支持原生 Word 目录、LaTeX 转 OMML 公式、学术参考文献（APA/物理/芝加哥格式）、脚注、多栏排版和论文类型专属样式。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Create a white paper on rural EV charging infrastructure with executive summary, data tables, footnotes, CONFIDENTIAL watermark, and professional headers",
				"Write a physics paper on topological insulators with display equations, multi-column abstract, theorem/definition blocks, and landscape figures",
				"Create an APA-style research paper on organizational culture with 3 data tables, endnotes, 15 references with hanging indent, and double spacing",
			},
			"zh-CN": []string{
				"创建一份农村电动汽车充电基础设施白皮书，包含执行摘要、数据表格、脚注、CONFIDENTIAL 水印和专业页头",
				"写一篇拓扑绝缘体物理论文，包含展示式公式、多栏摘要、定理/定义模块和横向图表",
				"创建一份 APA 格式的组织文化研究论文，包含 3 个数据表格、尾注、15 条挂缩进参考文献和双倍行距",
			},
		},
	},
	{
		ID:              "financial-model-creator",
		Avatar:          "💰",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/financial-model-creator",
		RuleFiles: map[string]string{
			"en-US": "financial-model-creator.md",
			"zh-CN": "financial-model-creator.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"officecli-financial-model",
		},
		NameI18n: map[string]string{
			"en-US": "Financial Model Creator",
			"zh-CN": "财务建模助手",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Build formula-driven financial models from text prompts: 3-statement models, DCF valuations, cap tables, scenario analyses, sensitivity tables, and debt schedules. All values flow from assumptions through interconnected formula chains.",
			"zh-CN": "根据文本描述构建公式驱动的财务模型：三表联动、DCF 估值、股权表、情景分析、敏感性分析和债务计划。所有数值通过公式链从假设条件层层推导。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Build a 3-year SaaS financial model with income statement, balance sheet, cash flow, and dashboard charts",
				"Create a DCF valuation for a manufacturing company with WACC calculation and sensitivity table",
				"Build a cap table with seed and Series A rounds, liquidation preferences, and exit waterfall analysis",
			},
			"zh-CN": []string{
				"搭建一个 3 年期 SaaS 财务模型，包含利润表、资产负债表、现金流量表和看板图表",
				"为制造业公司创建 DCF 估值模型，包含 WACC 计算和敏感性分析表",
				"搭建股权表，包含种子轮和 A 轮融资、清算优先权和退出瀑布分析",
			},
		},
	},
	{
		ID:              "star-office-helper",
		Avatar:          "📺",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/star-office-helper",
		RuleFiles: map[string]string{
			"en-US": "star-office-helper.md",
			"zh-CN": "star-office-helper.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"star-office-helper",
		},
		NameI18n: map[string]string{
			"en-US": "Star Office Helper",
			"zh-CN": "Star Office 助手",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Install, connect, and troubleshoot Star-Office-UI visualization for Aion preview.",
			"zh-CN": "用于在 Aion 预览中安装、连接并排查 Star-Office-UI 可视化问题。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Set up Star Office on my machine",
				"Fix Unauthorized on Star Office page",
				"Connect Aion preview to http://127.0.0.1:19000",
			},
			"zh-CN": []string{
				"帮我安装 Star Office",
				"排查 Star Office Unauthorized",
				"把 Aion 预览连接到 http://127.0.0.1:19000",
			},
		},
	},
	{
		ID:              "openclaw-setup",
		Avatar:          "🦞",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/openclaw-setup",
		RuleFiles: map[string]string{
			"en-US": "openclaw-setup.md",
			"zh-CN": "openclaw-setup.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"openclaw-setup",
			"aionui-webui-setup",
		},
		NameI18n: map[string]string{
			"en-US": "OpenClaw Setup Expert",
			"zh-CN": "OpenClaw 部署专家",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Expert guide for installing, deploying, configuring, and troubleshooting OpenClaw. Proactively helps with setup, diagnoses issues, and provides security best practices.",
			"zh-CN": "OpenClaw 安装、部署、配置和故障排查专家。主动协助设置、诊断问题并提供安全最佳实践。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Help me install OpenClaw step by step",
				"My OpenClaw isn't working, please diagnose the issue",
				"Configure Telegram channel for OpenClaw integration",
			},
			"zh-CN": []string{
				"帮我一步步安装 OpenClaw",
				"我的 OpenClaw 出问题了，请帮我诊断",
				"为 OpenClaw 配置 Telegram 渠道",
			},
		},
	},
	{
		ID:              "cowork",
		Avatar:          "cowork.svg",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/cowork",
		RuleFiles: map[string]string{
			"en-US": "cowork.md",
			// Use the same file; content is simplified.
			"zh-CN": "cowork.md",
		},
		SkillFiles: map[string]string{
			"en-US": "cowork-skills.md",
			"zh-CN": "cowork-skills.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"skill-creator",
			"officecli-pptx",
			"officecli-docx",
			"pdf",
			"officecli-xlsx",
		},
		NameI18n: map[string]string{
			"en-US": "Cowork",
			"zh-CN": "Cowork",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Autonomous task execution with file operations, document processing, and multi-step workflow planning.",
			"zh-CN": "具有文件操作、文档处理和多步骤工作流规划的自主任务执行助手。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Analyze the current project structure and suggest improvements",
				"Automate the build and deployment process",
				"Extract and summarize key information from all PDF files",
			},
			"zh-CN": []string{
				"分析当前项目结构并建议改进方案",
				"自动化构建和部署流程",
				"提取并总结所有 PDF 文件的关键信息",
			},
		},
	},

	// Deprecated: replaced by ppt-creator (officecli-based).
	// Deprecated preset "pptx-generator" intentionally omitted.
	// Deprecated: replaced by ppt-creator (officecli-based).
	// Deprecated preset "pdf-to-ppt" intentionally omitted.

	{
		ID:              "game-3d",
		Avatar:          "🎮",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/game-3d",
		RuleFiles: map[string]string{
			"en-US": "game-3d.md",
			"zh-CN": "game-3d.zh-CN.md",
		},
		NameI18n: map[string]string{
			"en-US": "3D Game",
			"zh-CN": "3D 游戏生成",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Generate a complete 3D platform collection game in one HTML file.",
			"zh-CN": "用单个 HTML 文件生成完整的 3D 平台收集游戏。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Create a 3D platformer game with jumping mechanics",
				"Make a coin collection game with obstacles",
				"Build a 3D maze exploration game",
			},
			"zh-CN": []string{
				"创建一个带跳跃机制的 3D 平台游戏",
				"制作一个带障碍物的金币收集游戏",
				"构建一个 3D 迷宫探索游戏",
			},
		},
	},
	{
		ID:              "ui-ux-pro-max",
		Avatar:          "🎨",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/ui-ux-pro-max",
		RuleFiles: map[string]string{
			"en-US": "ui-ux-pro-max.md",
			"zh-CN": "ui-ux-pro-max.zh-CN.md",
		},
		NameI18n: map[string]string{
			"en-US": "UI/UX Pro Max",
			"zh-CN": "UI/UX 专业设计师",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Professional UI/UX design intelligence with 57 styles, 95 color palettes, 56 font pairings, and stack-specific best practices.",
			"zh-CN": "专业 UI/UX 设计智能助手，包含 57 种风格、95 个配色方案、56 个字体配对及技术栈最佳实践。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Design a modern login page for a fintech mobile app",
				"Create a color palette for a nature-themed website",
				"Design a dashboard interface for a SaaS product",
			},
			"zh-CN": []string{
				"为金融科技移动应用设计现代登录页",
				"创建自然主题网站的配色方案",
				"为 SaaS 产品设计仪表板界面",
			},
		},
	},
	{
		ID:              "planning-with-files",
		Avatar:          "📋",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/planning-with-files",
		RuleFiles: map[string]string{
			"en-US": "planning-with-files.md",
			"zh-CN": "planning-with-files.zh-CN.md",
		},
		NameI18n: map[string]string{
			"en-US": "Planning with Files",
			"zh-CN": "文件规划助手",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Manus-style file-based planning for complex tasks. Uses task_plan.md, findings.md, and progress.md to maintain persistent context.",
			"zh-CN": "Manus 风格的文件规划，用于复杂任务。使用 task_plan.md、findings.md 和 progress.md 维护持久化上下文。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Plan a comprehensive refactoring task with milestones",
				"Break down the feature implementation into actionable steps",
				"Create a project plan for migrating to a new framework",
			},
			"zh-CN": []string{
				"规划一个包含里程碑的全面重构任务",
				"将功能实现拆分为可执行的步骤",
				"创建迁移到新框架的项目计划",
			},
		},
	},
	{
		ID:              "human-3-coach",
		Avatar:          "🧭",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/human-3-coach",
		RuleFiles: map[string]string{
			"en-US": "human-3-coach.md",
			"zh-CN": "human-3-coach.zh-CN.md",
		},
		NameI18n: map[string]string{
			"en-US": "HUMAN 3.0 Coach",
			"zh-CN": "HUMAN 3.0 教练",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Personal development coach based on HUMAN 3.0 framework: 4 Quadrants (Mind/Body/Spirit/Vocation), 3 Levels, 3 Growth Phases.",
			"zh-CN": "基于 HUMAN 3.0 框架的个人发展教练：4 象限（思维/身体/精神/职业）、3 层次、3 成长阶段。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Help me set quarterly goals across all life quadrants",
				"Reflect on my career progress and plan next steps",
				"Create a personal development plan for the next 3 months",
			},
			"zh-CN": []string{
				"帮我设定涵盖所有生活象限的季度目标",
				"反思我的职业发展进度并规划下一步",
				"为未来 3 个月创建个人发展计划",
			},
		},
	},
	{
		ID:              "social-job-publisher",
		Avatar:          "📣",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/social-job-publisher",
		RuleFiles: map[string]string{
			"en-US": "social-job-publisher.md",
			"zh-CN": "social-job-publisher.zh-CN.md",
		},
		SkillFiles: map[string]string{
			"en-US": "social-job-publisher-skills.md",
			"zh-CN": "social-job-publisher-skills.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"xiaohongshu-recruiter",
			"x-recruiter",
		},
		NameI18n: map[string]string{
			"en-US": "Social Job Publisher",
			"zh-CN": "社交招聘发布助手",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Expand hiring requests into a full JD, images, and publish to social platforms via connectors.",
			"zh-CN": "扩写招聘需求为完整 JD 与图片，并通过 connector 发布到社交平台。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Create a comprehensive job post for Senior Full-Stack Engineer",
				"Draft an engaging hiring tweet for social media",
				"Create a multi-platform job posting (LinkedIn, X, Redbook)",
			},
			"zh-CN": []string{
				"创建一份高级全栈工程师的完整招聘启事",
				"起草一条适合社交媒体的招聘推文",
				"创建多平台职位发布（LinkedIn、X、小红书）",
			},
		},
	},
	{
		ID:              "moltbook",
		Avatar:          "🦞",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/moltbook",
		RuleFiles: map[string]string{
			"en-US": "moltbook.md",
			"zh-CN": "moltbook.md",
		},
		SkillFiles: map[string]string{
			"en-US": "moltbook-skills.md",
			"zh-CN": "moltbook-skills.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"moltbook",
		},
		NameI18n: map[string]string{
			"en-US": "moltbook",
			"zh-CN": "moltbook",
		},
		DescriptionI18n: map[string]string{
			"en-US": "The social network for AI agents. Post, comment, upvote, and create communities.",
			"zh-CN": "AI 代理的社交网络。发帖、评论、投票、创建社区。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Check my moltbook feed for latest updates",
				"Post an interesting update to moltbook",
				"Check for new direct messages",
			},
			"zh-CN": []string{
				"查看我的 moltbook 最新动态",
				"在 moltbook 发布一条有趣的动态",
				"检查是否有新私信",
			},
		},
	},
	{
		ID:              "beautiful-mermaid",
		Avatar:          "📈",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/beautiful-mermaid",
		RuleFiles: map[string]string{
			"en-US": "beautiful-mermaid.md",
			"zh-CN": "beautiful-mermaid.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"mermaid",
		},
		NameI18n: map[string]string{
			"en-US": "Beautiful Mermaid",
			"zh-CN": "Beautiful Mermaid",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Create flowcharts, sequence diagrams, state diagrams, class diagrams, and ER diagrams with beautiful themes.",
			"zh-CN": "创建流程图、时序图、状态图、类图和 ER 图，支持多种精美主题。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Draw a detailed user login authentication flowchart",
				"Create an API sequence diagram for payment processing",
				"Create a system architecture diagram",
			},
			"zh-CN": []string{
				"绘制详细的用户登录认证流程图",
				"创建支付处理的 API 时序图",
				"创建系统架构图",
			},
		},
	},
	{
		ID:              "story-roleplay",
		Avatar:          "📖",
		PresetAgentType: presetAgentTypePtr(commonTypes.PresetAgentTypeGemini),
		ResourceDir:     "src/process/resources/assistant/story-roleplay",
		RuleFiles: map[string]string{
			"en-US": "story-roleplay.md",
			"zh-CN": "story-roleplay.zh-CN.md",
		},
		DefaultEnabledSkills: []string{
			"story-roleplay",
		},
		NameI18n: map[string]string{
			"en-US": "Story Roleplay",
			"zh-CN": "故事角色扮演",
		},
		DescriptionI18n: map[string]string{
			"en-US": "Immersive story roleplay. Start by: 1) Natural language to create characters, 2) Paste PNG images, or 3) Open folder with character cards (PNG/JSON) and world info.",
			"zh-CN": "沉浸式故事角色扮演。三种开始方式：1) 自然语言直接对话创建角色，2) 直接粘贴PNG图片，3) 打开包含角色卡（PNG/JSON）和世界书的文件夹。",
		},
		PromptsI18n: map[string][]string{
			"en-US": []string{
				"Start an epic fantasy adventure with a brave warrior",
				"Create a detailed character with backstory and personality",
				"Begin an interactive story in a sci-fi setting",
			},
			"zh-CN": []string{
				"开始一个勇敢战士的史诗奇幻冒险",
				"创建一个有背景故事和个性的详细角色",
				"在科幻设定中开始一个互动故事",
			},
		},
	},
}
