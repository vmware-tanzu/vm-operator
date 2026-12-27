// Copyright (c) 2021-2024 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package wcp

import "slices"

// Datastore represents VMODL output for datastore get on a vCenter.
type Datastore struct {
	Datastore string `json:"datastore"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	FreeSpace int    `json:"free_space"`
	Capacity  int    `json:"capacity"`
}

// BackingInfo represents datastore backing used for storing VMImages of the Content Library.
type BackingInfo struct {
	DatastoreID string `json:"datastore_id"`
	Type        string `json:"type"`
}

// StorageBackingInfo represents storage backing used for storing VMImages of the Content Library.
type StorageBackingInfo struct {
	StorageBackings []BackingInfo `json:"storage_backings"`
}

// SubscriptionInfo represents subscribed Content Library related information.
type SubscriptionInfo struct {
	AuthenticationMethod string `json:"authentication_method"`
	Password             string `json:"password"`
	SubscriptionURL      string `json:"subscription_url"`
	AutomaticSyncEnabled bool   `json:"automatic_sync_enabled"`
	OnDemand             bool   `json:"on_demand"`
}

type PublishInfo struct {
	AuthenticationMethod string `json:"authentication_method"`
	UserName             string `json:"user_name"`
	Password             string `json:"password"`
	Published            bool   `json:"published"`
	PublishURL           string `json:"publish_url"`
	PersistJSONEnabled   bool   `json:"persist_json_enabled"`
}

// ContentLibraryInfo represents VMODL output for content library get on a vCenter.
type ContentLibraryInfo struct {
	StorageBackingInfo

	CreationTime     string           `json:"creation_time"`
	LastModifiedTime string           `json:"last_modified_time"`
	ServerGUID       string           `json:"server_guid"`
	Description      string           `json:"description"`
	Type             string           `json:"type"`
	Version          string           `json:"version"`
	SubscriptionInfo SubscriptionInfo `json:"subscription_info"`
	PublishInfo      PublishInfo      `json:"publish_info"`
	Name             string           `json:"name"`
	ID               string           `json:"id"`
}

// ContentLibraryItemType represents different types of supported Content Library Objects.
type ContentLibraryItemType string

const (
	OVF ContentLibraryItemType = "ovf"
	ISO ContentLibraryItemType = "iso"
)

// mergeContentLibrarySpecs returns add followed by existing with duplicate
// libraries removed. The first occurrence of a library wins.
func mergeContentLibrarySpecs(add, existing []ContentLibrarySpec) []ContentLibrarySpec {
	all := append(slices.Clone(add), existing...)
	seen := make(map[string]struct{}, len(all))
	specs := make([]ContentLibrarySpec, 0, len(all))

	for _, cl := range all {
		if _, ok := seen[cl.ContentLibrary]; !ok {
			seen[cl.ContentLibrary] = struct{}{}
			specs = append(specs, cl)
		}
	}

	return specs
}

// removeContentLibrarySpecs returns existing without the given libraries.
func removeContentLibrarySpecs(existing []ContentLibrarySpec, ids []string) []ContentLibrarySpec {
	keep := make([]ContentLibrarySpec, 0, len(existing))

	for _, cl := range existing {
		if !slices.Contains(ids, cl.ContentLibrary) {
			keep = append(keep, cl)
		}
	}

	return keep
}
