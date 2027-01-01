---
change: fleet-pages-fixes
topic: Fleet
found-by: review
---

## Before

On the fleet pages, hiding a column of the devices table stopped its live updates for good. An account that may see some devices missed updates that also concerned other devices. An incomplete list of alarms said that all was well. A default filter that was cleared came back at the next update.

A saved filter took its own text as its name, could not be renamed, and could replace another one. "Select every match" could act on devices that joined after the table was drawn. The retry dialog named only the devices of the first page of results. Some trees and the device administration drew every device of a large estate at once.

## After

The table keeps its live updates with any column hidden, and a cleared filter stays cleared. Each account gets the updates of the devices it may see. An incomplete list says that it is incomplete.

Save and Rename ask for the name of the filter, and refuse a name that holds another filter. "Select every match" acts on the devices the table showed that still match, and names the ones it skipped. The retry dialog gives the full count, and says how many devices it does not name. Large trees load their rows in ranges when they are opened, and keep the opened rows through a live update. The administration pages for devices and labels have pages.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
