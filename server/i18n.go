package server

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

type localeResponseWriter struct {
	http.ResponseWriter
	lang string
}

func (w *localeResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *localeResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func requestLocale(r *http.Request) string {
	if r == nil {
		return "zh"
	}
	raw := strings.TrimSpace(r.Header.Get("Accept-Language"))
	if raw == "" {
		return "zh"
	}
	bestZh := -1.0
	bestNonZh := -1.0
	for _, part := range strings.Split(raw, ",") {
		seg := strings.TrimSpace(part)
		if seg == "" {
			continue
		}
		lang := seg
		q := 1.0
		if semi := strings.Index(seg, ";"); semi != -1 {
			lang = strings.TrimSpace(seg[:semi])
			for _, param := range strings.Split(seg[semi+1:], ";") {
				p := strings.TrimSpace(param)
				if strings.HasPrefix(strings.ToLower(p), "q=") {
					if parsed, err := strconv.ParseFloat(strings.TrimSpace(p[2:]), 64); err == nil {
						q = parsed
					}
				}
			}
		}
		if q <= 0 {
			continue
		}
		lower := strings.ToLower(lang)
		if lower == "zh" || strings.HasPrefix(lower, "zh-") {
			if q > bestZh {
				bestZh = q
			}
		} else if lower != "*" {
			if q > bestNonZh {
				bestNonZh = q
			}
		}
	}
	if bestNonZh > bestZh {
		return "en"
	}
	return "zh"
}

func withLocale(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lw := &localeResponseWriter{
			ResponseWriter: w,
			lang:           requestLocale(r),
		}
		next(lw, r)
	}
}

func localizeErrorForWriter(w http.ResponseWriter, msg string) string {
	if lw, ok := w.(*localeResponseWriter); ok && lw.lang == "en" {
		return translateServerErrorEN(msg)
	}
	return msg
}

var exactServerErrorsEN = map[string]string{
	// Rooms
	"SQLite 存储未就绪":    "SQLite storage is not ready",
	"群聊名称不能为空":        "Room name cannot be empty",
	"群聊名称不能超过 60 个字符": "Room name cannot exceed 60 characters",
	"请输入邀请码":          "Please enter an invite code",
	"邀请码无效或群聊已不存在":    "Invalid invite code or room no longer exists",
	"缺少房间 ID":         "Missing room ID",
	"群聊不存在":           "Room not found",
	"你不是该群聊成员":        "You are not a member of this room",
	"无权订阅该群聊":         "You do not have permission to subscribe to this room",
	"缺少 roomId":       "Missing roomId",
	"只能挂载自己已配对的设备":    "You can only mount your own paired devices",
	"受限分享设备禁止接入群聊协同":  "Shared devices cannot be mounted into collaborative rooms",
	"@名称仅支持 1-32 位字母、数字、汉字、下划线或短横线，且不能为 all": "@mention name must be 1-32 letters, digits, underscores, or hyphens, and cannot be 'all'",
	"请选择 Agent 引擎":         "Please select an agent engine",
	"最多回复次数不能小于 0（0 表示不限）": "Max replies cannot be negative (0 = unlimited)",
	"未找到该群 Agent":          "Room agent not found",
	"仅设备主人本人可以修改自己在群内的 Agent 权限或配置": "Only the device owner can change their agent's permissions or settings",
	"@名称格式无效":             "Invalid @mention name format",
	"群内 @名称已被占用":          "This @mention name is already taken in this room",
	"缺少 roomId 或 agentId": "Missing roomId or agentId",
	"无权移除其他成员的 Agent":     "You cannot remove another member's agent",
	"消息内容或图片不能为空":         "Message content or image cannot be empty",
	"仅群主或管理员可解散群聊":        "Only the room owner or server admin can dissolve this room",
	"未授权的设备回调请求":          "Unauthorized device callback request",

	// Agent update
	"等待更新后的 Agent 上线超时":       "Timed out waiting for updated agent to come back online",
	"当前设备平台不支持远程更新":           "Remote updates are not supported for this device platform",
	"当前设备平台的更新包尚未发布":          "No update package published for this device platform yet",
	"发布的 Agent 更新包无效":         "Published agent update package is invalid",
	"发布的 Agent 更新包平台或版本不匹配":   "Published agent update package platform or version mismatch",
	"当前发布版本尚无对应平台的 Agent 更新包": "No agent update package available for this platform in the current release",
	"读取 Agent 更新包失败":          "Failed to read agent update package",
	"设备未绑定":                   "Device is not paired",
	"受限分享会话禁止远程升级或重启设备":       "Shared sessions cannot remotely update or restart devices",
	"更新请求须使用 JSON":            "Update request must use JSON",
	"设备需要在线并且支持远程更新":          "Device must be online and support remote updates",
	"设备状态已变化，请重新获取":           "Device state has changed; please refresh",
	"保存设备更新请求失败":              "Failed to save device update request",
	"设备重启后未运行目标版本":            "Device did not come back on the target version after restart",

	// Assets
	"未授权的访问请求: 请先完成设备扫码绑定": "Unauthorized: please pair a device first",
	"未授权的访问请求: 请先扫码绑定设备":   "Unauthorized: please pair a device first",
	"附件存储未就绪":              "Attachment storage is not ready",
	"未找到上传文件":              "Uploaded file not found",
	"缺少 key 参数":            "Missing key parameter",
	"越权访问: 您没有权限查看此任务附件":   "Forbidden: you do not have permission to view this task attachment",
	"越权访问: 设备无权查看此任务附件":    "Forbidden: device is not authorized to view this task attachment",
	"未授权请求":                "Unauthorized request",
	"无效的 taskId 参数":        "Invalid taskId parameter",
	"无法校验该任务附件归属":          "Unable to verify ownership of this task attachment",
	"无权删除该任务附件":            "You do not have permission to delete this task attachment",
	"受限分享会话禁止删除任务附件":       "Shared sessions cannot delete task attachments",

	// Broker / Pairing / Auth
	"偏好配置超过大小限制":           "Preferences payload exceeds size limit",
	"未绑定设备或会话已失效，请先扫码绑定电脑": "No paired device or session expired; please pair your computer first",
	"未授权的设备请求: 当前服务器已开启邀请制准入（invite），首次接入请提供有效的 Enroll Token（--enroll-token）": "Unauthorized device: server requires invite-only enrollment. Provide a valid --enroll-token on first connection.",
	"未授权的设备请求: 缺少有效的设备密钥":                  "Unauthorized device request: missing valid device secret",
	"无权为该设备创建分享配对码":                        "You do not have permission to create a share code for this device",
	"受限分享会话无权二次分享设备":                       "Shared sessions cannot re-share devices",
	"配对码校验失败次数过多，请稍后再试":                    "Too many failed pairing attempts; please try again later",
	"配对码验证失败次数过多，请稍后再试":                    "Too many failed pairing verification attempts; please try again later",
	"配对码不存在或已过期，请在电脑终端重新运行 `airhelm pair`": "Pairing code not found or expired. Run `airhelm pair` again in your terminal.",
	"请先绑定至少一台设备后再生成同步码":                    "Pair at least one device before generating a sync code",
	"当前为受限分享会话，不支持同步到其他设备":                 "Shared sessions cannot be synced to other browsers",
	"未授权的设备请求":                             "Unauthorized device request",
	"配对码不存在":                               "Pairing code not found",
	"无权查看该设备的授权会话":                         "You do not have permission to view sessions for this device",
	"无权操作该设备的会话":                           "You do not have permission to manage sessions for this device",
	"受限分享会话仅允许注销当前自己，无权踢出其他会话":             "Shared sessions can only sign out themselves and cannot revoke other sessions",
	"未授权的操作":                               "Unauthorized action",
	"无权修改其他设备的分享权限":                        "You do not have permission to modify share permissions for other devices",
	"缺少目标 sessionId":                       "Missing target sessionId",
	"缺少 sessionId 或 deviceId":              "Missing sessionId or deviceId",
	"无权操作该设备的分享授权":                         "You do not have permission to manage share grants for this device",
	"仅设备拥有者可调整分享权限":                        "Only the device owner can update share permissions",
	"请提供设备名称":                              "Please provide a device name",
	"受限分享会话不可重命名设备":                        "Shared sessions cannot rename devices",
	"设备名称最多 40 个字符，且须为单行":                  "Device name must be 40 characters or fewer on a single line",
	"保存设备名称失败":                             "Failed to save device name",
	"未授权的设备心跳: 缺少有效设备密钥":                   "Unauthorized device heartbeat: missing valid device secret",
	"未授权的设备心跳: 设备密钥无效":                     "Unauthorized device heartbeat: invalid device secret",
	"设备未绑定或授权已过期":                          "Device is not paired or authorization expired",
	"当前分享会话为只读权限，禁止使用 auto 自动放行模式":         "Current shared session is read-only; auto approval mode is disabled",
	"当前分享会话最高仅支持 ask 审批写入，禁止使用 auto":       "Current shared session allows at most 'ask' approval; auto mode is disabled",
	"当前分享会话为只读权限，禁止切换为写入审批模式":              "Current shared session is read-only; write approval mode is disabled",
	"无效的执行权限模式":                            "Invalid approval mode",
	"未找到有效配对会话":                            "No valid paired session found",
	"当前会话尚未绑定任何设备":                         "No devices paired to the current session",
	"当前仅包含受限分享设备或未选中自有设备，不支持同步":            "Only shared devices or no owned devices selected; sync is not supported",
	"配对码不存在或已失效，请重新生成":                     "Pairing code not found or invalid; please generate a new one",
	"配对码已过期，请重新生成":                         "Pairing code expired; please generate a new one",
	"该配对码已被使用，请重新生成":                       "Pairing code has already been used; please generate a new one",
	"目标会话未绑定该设备":                           "Target session is not paired with this device",
	"拥有者会话无需且不可修改分享权限":                     "Owner session share permissions cannot be modified",

	// Tasks / Projects / Config / Worktrees / Sources / Admin
	"请提供项目名称和有效操作":                                             "Please provide a project name and valid action",
	"受限分享会话无权操作未授权项目":                                          "Shared session is not authorized to modify this project",
	"保存项目失败":                                                   "Failed to save project",
	"项目名称不合法（1-64位，不可含路径分隔符）":                                  "Invalid project name (1-64 chars, no path separators)",
	"项目路径不合法（最多 512 字符，不可含控制字符）":                               "Invalid project path (max 512 chars, no control characters)",
	"受限分享会话禁止初始化新项目":                                           "Shared sessions cannot initialize new projects",
	"目标设备当前离线，无法在工作区初始化项目":                                     "Target device is offline and cannot initialize a project",
	"等待本地设备初始化项目超时，请稍后刷新查看":                                    "Timed out waiting for device to initialize project; refresh shortly",
	"目录路径格式不合法":                                                "Invalid directory path format",
	"受限分享会话禁止浏览本机目录":                                           "Shared sessions cannot browse local directories",
	"目标设备当前离线，无法浏览本机目录":                                        "Target device is offline and cannot browse directories",
	"目标设备的 airhelm 版本暂不支持目录浏览，请升级并重启本机 airhelm 后重试":            "Target device's airhelm version does not support directory browsing; please upgrade and restart airhelm",
	"解析目录列表失败":                                                 "Failed to parse directory listing",
	"读取本地目录超时，请稍后重试或切换手动输入":                                    "Timed out reading local directory; retry or enter path manually",
	"受限分享会话无权查看或修改设备配置":                                        "Shared sessions cannot view or modify device config",
	"目标设备当前离线，无法读取或更新设备配置":                                     "Target device is offline and cannot read or update config",
	"目标设备的 airhelm 版本暂不支持远程配置，请升级并重启本机 airhelm 后重试":            "Target device's airhelm version does not support remote config; please upgrade and restart airhelm",
	"解析设备配置失败":                                                 "Failed to parse device configuration",
	"等待本地设备响应超时，请稍后重试":                                         "Timed out waiting for local device response; please try again",
	"缺少任务 ID 参数":                                               "Missing task ID parameter",
	"无权访问此任务会话":                                                "You do not have permission to access this task session",
	"受限分享会话无权访问此仓库的任务":                                         "Shared session does not have access to tasks in this repository",
	"未授权的设备流订阅: 设备密钥无效":                                        "Unauthorized device stream subscription: invalid device secret",
	"多个在线设备上报了同一原生会话，无法确认控制目标":                                 "Multiple online devices reported the same native session; target device is ambiguous",
	"受限分享会话无权操作此仓库的任务":                                         "Shared session is not authorized to control tasks in this repository",
	"当前分享会话为只读权限，禁止切换挂载仓库并执行写入":                                "Current shared session is read-only; switching repos for writes is disabled",
	"当前分享会话为只读权限，禁止批准写入执行或修改审批规则":                              "Current shared session is read-only; approving writes or editing approval rules is disabled",
	"当前分享会话为只读权限，禁止回滚或修改工作区文件":                                 "Current shared session is read-only; discarding or modifying workspace files is disabled",
	"目标电脑设备已离线，无法下发实时控制指令":                                     "Target device is offline and cannot receive live commands",
	"缺少要还原的文件路径 filePath":                                      "Missing filePath to discard",
	"排障内容不能为空":                                                 "Prompt content cannot be empty",
	"所选设备已离线，无法发起会话":                                           "Selected device is offline and cannot start a session",
	"所选设备缺少目标仓库或可用引擎":                                          "Selected device is missing the target repository or available engine",
	"未检测到在线的已绑定电脑设备，请在本地终端执行 `airhelm up -d`":                  "No online paired computer found. Run `airhelm up -d` in your local terminal.",
	"该平台不支持站内额度刷新":                                             "This engine does not support in-app quota refresh",
	"另一平台正在刷新，请稍后重试":                                           "Another engine is currently refreshing; please try again shortly",
	"请更新本机 Agent 后再刷新单个平台额度":                                   "Please update your local airhelm agent before refreshing individual engine quotas",
	"会话删除记录不可用":                                                "Task deletion store is unavailable",
	"任务不存在或您无权删除此任务":                                           "Task not found or you do not have permission to delete it",
	"受限分享会话禁止删除任务":                                             "Shared sessions cannot delete tasks",
	"无法保存会话删除记录，请重试":                                           "Failed to save task deletion record; please retry",
	"当前没有在线的已绑定设备，无法下发实时刷新体检指令":                                "No online paired devices available to run a live doctor refresh",
	"设备授权已过期或已解除绑定":                                            "Device authorization expired or device has been unbound",
	"仅服务器管理员可执行此操作":                                            "Only server administrators can perform this action",
	"缺少准入码 ID":                                                 "Missing enroll token ID",
	"缺少 deviceId":                                              "Missing deviceId",
	"未找到该设备":                                                   "Device not found",
	"该会话还有一条指令等待引擎确认":                                          "Another prompt is still waiting for engine confirmation in this session",
	"目标设备的 airhelm 版本暂不支持 Worktree 可视化管理，请升级并重启本机 airhelm 后重试": "Target device's airhelm version does not support Worktree management; please upgrade and restart airhelm",
	"解析 Worktree 列表失败":                                         "Failed to parse worktree list",
	"不支持的清理模式":                                                 "Unsupported prune mode",
	"缺少目标 worktree 路径":                                         "Missing target worktree path",
	"目标设备的 airhelm 版本暂不支持远程清理 Worktree，请升级并重启本机 airhelm 后重试":   "Target device's airhelm version does not support remote worktree pruning; please upgrade and restart airhelm",
	"解析 Worktree 清理结果失败":                                       "Failed to parse worktree prune result",
	"等待本地设备清理 Worktree 超时，请稍后刷新查看":                             "Timed out waiting for device to prune worktree; refresh shortly",
	"无权访问该设备的数据源插件":                                            "You do not have permission to access source plugins on this device",
	"受限分享会话禁止访问外部数据源插件":                                        "Shared sessions cannot access external source plugins",
}

var (
	reRetryAfterSec     = regexp.MustCompile(`^尝试过于频繁，请 (\d+) 秒后再试$`)
	reRoomMentionExists = regexp.MustCompile(`^群里已存在 @(.+)，请换一个好区分的名字$`)
	reTaskNotFound      = regexp.MustCompile(`^未找到编号为 (.+) 的任务$`)
	reBoundTaskNotFound = regexp.MustCompile(`^在已绑定设备中未找到任务 (.+)，请确认本地 airhelm 正在运行$`)
	reShareRepoDenied   = regexp.MustCompile(`^受限分享会话无权操作仓库【(.+)】$`)
	reShareEngineDenied = regexp.MustCompile(`^受限分享会话无权使用引擎【(.+)】$`)
	reRepoDeviceOffline = regexp.MustCompile(`^未在已绑定设备中检测到包含【(.+)】仓库且运行中的 airhelm，请确认本地守护节点已启动$`)
	rePrebuiltNotFound  = regexp.MustCompile(`^预编译产物 (.+) 尚未发布，请先构建对应二进制$`)
)

func translateServerErrorEN(msg string) string {
	trimmed := strings.TrimSpace(msg)
	if translated, ok := exactServerErrorsEN[trimmed]; ok {
		return translated
	}
	if rest, ok := strings.CutPrefix(trimmed, "解析上传表单失败: "); ok {
		return "Failed to parse upload form: " + rest
	}
	if rest, ok := strings.CutPrefix(trimmed, "读取上传数据失败: "); ok {
		return "Failed to read uploaded data: " + rest
	}
	if m := reRetryAfterSec.FindStringSubmatch(trimmed); m != nil {
		return fmt.Sprintf("Too many attempts. Please try again in %s second(s).", m[1])
	}
	if m := reRoomMentionExists.FindStringSubmatch(trimmed); m != nil {
		return fmt.Sprintf("@%s already exists in this room. Please choose a different name.", m[1])
	}
	if m := reTaskNotFound.FindStringSubmatch(trimmed); m != nil {
		return fmt.Sprintf("Task %s not found", m[1])
	}
	if m := reBoundTaskNotFound.FindStringSubmatch(trimmed); m != nil {
		return fmt.Sprintf("Task %s not found on bound devices. Make sure local airhelm is running.", m[1])
	}
	if m := reShareRepoDenied.FindStringSubmatch(trimmed); m != nil {
		return fmt.Sprintf("Shared session is not authorized to access repository [%s]", m[1])
	}
	if m := reShareEngineDenied.FindStringSubmatch(trimmed); m != nil {
		return fmt.Sprintf("Shared session is not authorized to use engine [%s]", m[1])
	}
	if m := reRepoDeviceOffline.FindStringSubmatch(trimmed); m != nil {
		return fmt.Sprintf("No online airhelm device with repository [%s] found. Make sure your local daemon is running.", m[1])
	}
	if m := rePrebuiltNotFound.FindStringSubmatch(trimmed); m != nil {
		return fmt.Sprintf("Prebuilt binary %s is not published yet. Build the target binary first.", m[1])
	}
	return msg
}
