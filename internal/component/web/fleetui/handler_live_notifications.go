// Design: docs/architecture/fleet-interface.md -- bounded notification fragment backed by NotificationSource
// Related: source_events.go -- NotificationSource contract
// Related: component_toast.templ -- Toast and notificationsBatch templates
// Related: assets/fleet.js -- fetches notifications with sealed cursor and deduplicates by toast ID

package fleetui

import (
	"context"
	"strings"

	"github.com/a-h/templ"
)

const (
	fragmentNotifications = "notifications"
	streamCmdTasks        = "show fleet task"
)

// notificationsFragment answers newly visible toast notifications since the
// sealed cursor carried in item, along with the updated sealed cursor.
func notificationsFragment(ctx context.Context, request *PageRequest, item string) (templ.Component, error) {
	viewer, err := ViewerOf(ctx)
	if err != nil {
		return nil, err
	}

	notifier, supported := request.Source.EventPart.(NotificationSource)
	// refuse-by-default: guards notificationsBatch -- sources without NotificationSource render an empty batch and empty cursor so no toasts replay
	if !supported {
		return notificationsBatch("", nil), nil
	}

	account := viewer.Identity().Username
	if item == "" {
		batch, readErr := notifier.ReadNotifications(ctx, NotificationRequest{
			Cursor:  "",
			Account: account,
		})
		if readErr != nil {
			return nil, readErr
		}
		return notificationsBatch(batch.NextCursor, nil), nil
	}

	readableDevices, hubScope, err := notificationReadableDevices(request, viewer)
	if err != nil {
		return nil, err
	}
	allowHubOnPage := hubScope && request.Address.Kind == ObjectEstate
	pageScope := notificationPageScope(request)

	allowDeviceFn := func(dev string) bool {
		_, ok := readableDevices[dev]
		return ok
	}

	batch, err := notifier.ReadNotifications(ctx, NotificationRequest{
		Cursor:      item,
		Account:     account,
		AllowAlarm:  true,
		AllowTask:   true,
		AllowHub:    allowHubOnPage,
		AllowDevice: allowDeviceFn,
	})
	if err != nil {
		return nil, err
	}

	inScopeAlarms, hasTask := classifyNotificationCandidates(&batch, pageScope, allowHubOnPage)
	allowAlarm := true
	allowTask := true
	if len(inScopeAlarms) > 0 || batch.Missed {
		allowAlarm = viewer.MayRunReadOnly(streamCmdAlarm)
	}
	if hasTask || batch.Missed {
		allowTask = viewer.MayRunReadOnly(streamCmdTasks)
	}

	if batch.Missed && (!allowAlarm || !allowTask) {
		batch, err = notifier.ReadNotifications(ctx, NotificationRequest{
			Cursor:      item,
			Account:     account,
			AllowAlarm:  allowAlarm,
			AllowTask:   allowTask,
			AllowHub:    allowHubOnPage && allowAlarm,
			AllowDevice: allowDeviceFn,
		})
		if err != nil {
			return nil, err
		}
	}

	toasts := buildNotificationToasts(request, &batch, pageScope, allowHubOnPage, allowAlarm, allowTask)
	return notificationsBatch(batch.NextCursor, toasts), nil
}

func notificationReadableDevices(request *PageRequest, viewer *Viewer) (map[string]struct{}, bool, error) {
	if vis, ok := request.Source.EventPart.(EventVisibility); ok {
		return vis.ReadableDevices(viewer.Identity())
	}
	readable := viewNames(request.Snapshot.Views)
	return readable, true, nil
}

func notificationPageScope(request *PageRequest) map[string]struct{} {
	if request.Address.Kind == ObjectEstate {
		return nil
	}
	if request.Address.Kind == ObjectTasks {
		return nil
	}
	if request.Address.Kind == ObjectAdmin {
		return nil
	}
	devices, err := activityDevices(request)
	// refuse-by-default: guards notificationInPageScope -- an unreadable or missing group or device scope matches zero devices rather than leaking out-of-scope alarm toasts
	if err != nil {
		return map[string]struct{}{}
	}
	return viewNames(devices)
}

func notificationInPageScope(item *NotificationItem, pageScope map[string]struct{}, allowHubOnPage bool) bool {
	if item.HubScope {
		return allowHubOnPage
	}
	if pageScope == nil {
		return true
	}
	_, ok := pageScope[item.Device]
	return ok
}

func classifyNotificationCandidates(batch *NotificationBatch, pageScope map[string]struct{}, allowHubOnPage bool) ([]NotificationItem, bool) {
	var inScopeAlarms []NotificationItem
	hasTask := false
	for i := range batch.Items {
		item := &batch.Items[i]
		if item.Kind == NotificationAlarmShown && notificationInPageScope(item, pageScope, allowHubOnPage) {
			inScopeAlarms = append(inScopeAlarms, *item)
		}
		if item.Kind == NotificationTaskEnded {
			hasTask = true
		}
	}
	return inScopeAlarms, hasTask
}

func buildNotificationToasts(
	request *PageRequest,
	batch *NotificationBatch,
	pageScope map[string]struct{},
	allowHubOnPage bool,
	allowAlarm bool,
	allowTask bool,
) []ToastView {
	var toasts []ToastView
	if batch.Missed {
		toasts = append(toasts, missedNotificationsToast(request, allowAlarm, allowTask))
	}

	for i := range batch.Items {
		item := &batch.Items[i]
		switch item.Kind {
		case NotificationAlarmShown:
			if !allowAlarm {
				continue
			}
			if !notificationInPageScope(item, pageScope, allowHubOnPage) {
				continue
			}
			toasts = append(toasts, alarmNotificationToast(request, item))
		case NotificationTaskEnded:
			if !allowTask {
				continue
			}
			toasts = append(toasts, taskNotificationToast(request, item))
		case NotificationUnspecified:
		}
	}
	return toasts
}

func missedNotificationsToast(request *PageRequest, allowAlarm, allowTask bool) ToastView {
	var links []LinkView
	if allowAlarm {
		alarmsAddr := Address{Kind: ObjectEstate, Tab: activityTabAlarms, View: linkView(request)}
		links = append(links, LinkView{Label: "Alarms", Href: alarmsAddr.String()})
	}
	if allowTask {
		tasksAddr := Address{Kind: ObjectTasks, View: linkView(request)}
		links = append(links, LinkView{Label: "Tasks", Href: tasksAddr.String()})
	}
	return ToastView{
		Level:   ToastInformational,
		Message: "Some notifications may have been missed.",
		Detail:  "Open the Alarms tab or the Tasks page to review recent activity.",
		Links:   links,
	}
}

func alarmNotificationToast(request *PageRequest, item *NotificationItem) ToastView {
	prefix := "Hub: "
	if !item.HubScope && item.Device != "" {
		prefix = item.Device + ": "
	}
	addr := Address{Kind: ObjectEstate, Tab: activityTabAlarms, View: linkView(request)}
	addr.View.Row = item.AlarmID
	return ToastView{
		ID:      item.ToastID,
		Level:   ToastError,
		Message: prefix + item.Summary,
		Detail:  item.Detail,
		Link:    &LinkView{Label: "Open alarm", Href: addr.String()},
	}
}

func taskNotificationToast(request *PageRequest, item *NotificationItem) ToastView {
	kindWords := item.TaskKindWords
	if kindWords == "" {
		kindWords = item.TaskKind
	}
	stateWord := strings.ToLower(item.TaskState.String())
	if stateWord == "" {
		stateWord = "ended"
	}
	addr := Address{Kind: ObjectTasks, View: linkView(request)}
	addr.View.Row = item.TaskID

	level := ToastError
	switch item.TaskState {
	case TaskStateSucceeded:
		level = ToastSuccess
	case TaskStateCanceled, TaskStateReplaced, TaskStateSkipped:
		level = ToastInformational
	case TaskStatePartlyFailed:
		level = ToastWarning
	case TaskStateFailed, TaskStateUnspecified, TaskStatePending, TaskStateRunning, TaskStateWaiting, TaskStateUnknown:
		level = ToastError
	}

	return ToastView{
		ID:      item.ToastID,
		Level:   level,
		Message: kindWords + " " + item.TaskID + " " + stateWord + ".",
		Detail:  item.Summary,
		Link:    &LinkView{Label: wordOpenTask, Href: addr.String()},
	}
}
