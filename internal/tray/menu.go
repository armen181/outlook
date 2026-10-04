package tray

import dbus "github.com/godbus/dbus/v5"

// LayoutItem is the dbusmenu layout node (signature (ia{sv}av)).
type LayoutItem struct {
	ID         int32
	Properties map[string]dbus.Variant
	Children   []dbus.Variant
}

type menuObject struct{ t *Tray }

func (o *menuObject) GetLayout(parentID int32, recursionDepth int32, propertyNames []string) (uint32, LayoutItem, *dbus.Error) {
	t := o.t
	t.mu.Lock()
	defer t.mu.Unlock()

	root := LayoutItem{
		ID:         0,
		Properties: map[string]dbus.Variant{},
		Children:   make([]dbus.Variant, 0, len(t.items)),
	}
	for _, item := range t.items {
		props := map[string]dbus.Variant{
			"label":   dbus.MakeVariant(item.Label),
			"enabled": dbus.MakeVariant(item.Enabled),
			"visible": dbus.MakeVariant(true),
		}
		if item.Separator {
			props["type"] = dbus.MakeVariant("separator")
		} else {
			props["type"] = dbus.MakeVariant("standard")
		}
		root.Children = append(root.Children, dbus.MakeVariant(LayoutItem{
			ID:         item.ID,
			Properties: props,
		}))
	}
	return t.revision, root, nil
}

func (o *menuObject) GetGroupProperties(ids []int32, propertyNames []string) ([]struct {
	ID         int32
	Properties map[string]dbus.Variant
}, *dbus.Error) {
	return nil, nil
}

func (o *menuObject) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	return dbus.MakeVariant(""), nil
}
