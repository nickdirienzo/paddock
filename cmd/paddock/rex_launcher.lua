rex.action{
  name = "paddock_new",
  title = "New Paddock Task",
  category = "Paddock",
  keywords = "agent codex claude launch prompt repository",
  run = function(ctx)
    if not ctx.session_id then
      error("Open a Rex session before creating a Paddock task.", 0)
    end
    local command = @LAUNCHER_COMMAND@
    if ctx.client_id then
      command[#command + 1] = "--client"
      command[#command + 1] = ctx.client_id
    end
    local cwd = os.getenv("HOME")
    if ctx.block_id then
      local process = rex.block.call("com.superlogical.terminal", "process", {
        block_id = ctx.block_id,
      })
      if process and process.foreground and process.foreground.cwd then
        cwd = process.foreground.cwd
      end
    end
    local layer, err = rex.session.new_layer{
      bounds = { 0.12, 0.10, 0.76, 0.80 },
      focus = true,
      layout = {
        block = {
          flavor = "com.superlogical.terminal.shell",
          label = "New Paddock Task",
          options = { command = command, cwd = cwd, shell = "none" },
        },
      },
    }
    if not layer then error(err, 0) end
    return layer
  end,
}
rex.bind(@SHORTCUT@, "paddock_new")

rex.action{
  name = "paddock_requests",
  title = "OpenShell Requests",
  category = "Paddock",
  keywords = "network access review approve reject ignore split pane",
  run = function(ctx)
    if not ctx.session_id then error("Open a Rex session to review requests.", 0) end
    local view, err = rex.session.view{}
    if not view then error(err, 0) end
    local window_id = ctx.window_id or view.active_window_id
    local anchor, old_drawer
    for _, window in ipairs(view.windows) do
      if window.window_id == window_id then
        for _, layer in ipairs(window.layers) do
          for _, block in ipairs(layer.blocks or {}) do
            if layer.kind == "tiled" then
              if block.label == "OpenShell Requests" then
                local result, why = rex.session.focus_block{ block_id = block.block_id }
                if not result then error(why, 0) end
                return result
              end
              if not anchor or block.block_id == (ctx.block_id or window.focused_block_id) then
                anchor = block.block_id
              end
            elseif block.label == "OpenShell Requests" and #layer.blocks == 1 then
              old_drawer = layer.layer_id
            end
          end
        end
      end
    end
    if not anchor then error("Open a shell in the tab before splitting it.", 0) end
    local split, why = rex.session.new_split{
      anchor_id = anchor, direction = "horizontal", side = "after", ratio = 0.60, focus = false,
      layout = { block = {
        flavor = "com.superlogical.terminal.shell", label = "OpenShell Requests",
        options = { command = @REQUESTS_COMMAND@, shell = "none" },
      } },
    }
    if not split then error(why, 0) end
    if old_drawer then
      local minimized, err = rex.call("session.set_layer_state", {
        session_id = ctx.session_id, layer_id = old_drawer, state = "minimized",
      })
      if not minimized then error(err, 0) end
    end
    return split
  end,
}
rex.bind(@REQUESTS_KEY@, "paddock_requests")
