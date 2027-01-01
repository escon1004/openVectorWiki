package route

import (
	"opennamu/route/tool"
)

func View_addon(config tool.Config, name string) string {
	db := tool.DB_connect()
	defer tool.DB_close(db)

	link := tool.Addon_path + name
	title := ""
	if list, err := tool.Addon_list_load(); err == nil {
		for _, addon := range list.Addons {
			if addon.Name == name {
				title = addon.Title
			}
		}
	}
	if title == "" {
		return ""
	}

	data := `<iframe class="opennamu_addon_frame" title="` + tool.HTML_escape(title) + `"></iframe>` +
		`<script>(() => {
			const frame = document.querySelector(".opennamu_addon_frame");
			frame.src = "` + link + `/" + location.hash;
			addEventListener("message", event => {
				const hash = event.data?.addon_hash;
				if(event.source === frame.contentWindow && typeof hash === "string" && (hash === "" || hash.startsWith("#"))) {
					history.replaceState(null, "", location.pathname + hash);
				}
			});
		})();</script>`

	return tool.Get_template(db, config, title, data, []any{}, [][]any{}, map[string]string{})
}
