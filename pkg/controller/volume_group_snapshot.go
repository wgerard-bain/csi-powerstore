/*
 *
 * Copyright © 2022-2024 Dell Inc. or its subsidiaries. All Rights Reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *      http://www.apache.org/licenses/LICENSE-2.0
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 */

package controller

import (
	"context"
	"strings"
	"time"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/dell/csi-powerstore/v2/core"
	"github.com/dell/csi-powerstore/v2/pkg/array"
	"github.com/dell/csi-powerstore/v2/pkg/identifiers"
	vgsext "github.com/dell/dell-csi-extensions/volumeGroupSnapshot"
	"github.com/dell/gopowerstore"
	log "github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// VGSStateReady represents the ready state for volume group snapshots
const VGSStateReady = "Ready"

// CreateVolumeGroupSnapshot creates a volume group snapshot
func (s *Service) CreateVolumeGroupSnapshot(ctx context.Context, request *vgsext.CreateVolumeGroupSnapshotRequest) (*vgsext.CreateVolumeGroupSnapshotResponse, error) {
	log.Infof("CreateVolumeGroupSnapshot called with req: %v", request)

	err := validateCreateVGSRequest(request)
	if err != nil {
		log.Errorf("Error from CreateVolumeGroupSnapshot: %v ", err)
		return nil, err
	}

	var reqParams gopowerstore.VolumeGroupSnapshotCreate
	reqParams.Name = request.GetName()

	parsedVolHandle := strings.Split(request.SourceVolumeIDs[0], "/")
	var arr string
	if len(parsedVolHandle) >= 2 {
		arr = parsedVolHandle[1]
	}

	var sourceVols []string
	var volGroup gopowerstore.VolumeGroup
	var snapsList []*vgsext.Snapshot
	var int64CreationTime int64
	var existingVgID string

	for _, v := range request.GetSourceVolumeIDs() {
		sourceVols = append(sourceVols, strings.Split(v, "/")[0])
	}

	// Create volume group parameters
	vgParams := gopowerstore.VolumeGroupCreate{
		Name:      request.GetName(),
		VolumeIDs: sourceVols,
	}

	gotVg, err := s.Arrays()[arr].GetClient().GetVolumeGroupByName(ctx, request.GetName())
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.NotFound()) {
			return nil, status.Errorf(codes.Internal, "Error getting volume group by name: %s", err.Error())
		}
	}

	// Check whether volume group already exists, if yes proceed to create a snapshot else create a new volume group
	if gotVg.ID != "" {
		existingVgID = gotVg.ID
		// Add members to existing volume group before taking snapshot
		_, err := s.Arrays()[arr].GetClient().AddMembersToVolumeGroup(ctx, &gopowerstore.VolumeGroupMembers{VolumeIDs: sourceVols}, existingVgID)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
				return nil, status.Errorf(codes.Internal, "Error adding volume group members: %s", err.Error())
			}
		}
	} else {
		r, err := s.Arrays()[arr].GetClient().GetVolumeGroupsByVolumeID(ctx, vgParams.VolumeIDs[0])
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.NotFound()) {
				return nil, status.Errorf(codes.Internal, "Error getting volume group by volume ID: %s", err.Error())
			}
		}
		if len(r.VolumeGroup) == 0 {
			resp, err := s.Arrays()[arr].GetClient().CreateVolumeGroup(ctx, &vgParams)
			if err != nil {
				if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
					return nil, status.Errorf(codes.Internal, "Error creating volume group: %s", err.Error())
				}
			}
			if resp.ID != "" {
				existingVgID = resp.ID
			}
		} else {
			existingVgID = r.VolumeGroup[0].ID
		}
	}

	if existingVgID != "" {
		resp, err := s.Arrays()[arr].GetClient().CreateVolumeGroupSnapshot(ctx, existingVgID, &reqParams)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
				return nil, status.Errorf(codes.Internal, "Error creating volume group snapshot: %s", err.Error())
			}
		}

		volGroup, err = s.Arrays()[arr].GetClient().GetVolumeGroup(ctx, resp.ID)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
				return nil, status.Errorf(codes.Internal, "Error getting volume group snapshot: %s", err.Error())
			}
		}
		etime, _ := time.Parse(time.RFC3339, volGroup.CreationTimeStamp)
		int64CreationTime = etime.Unix() * 1000000000 // convert to nanoseconds

		for _, v := range volGroup.Volumes {
			var snapState bool
			if v.State == VGSStateReady {
				snapState = true
			}
			volID := strings.Split(request.SourceVolumeIDs[0], "/")
			if len(volID) >= 3 {
				snapsList = append(snapsList, &vgsext.Snapshot{
					Name:          v.Name,
					SnapId:        v.ID + "/" + arr + "/" + volID[2],
					ReadyToUse:    snapState,
					CapacityBytes: v.Size,
					SourceId:      v.ProtectionData.SourceID + "/" + arr + "/" + volID[2],
					CreationTime:  int64CreationTime,
				})
			}
		}
	}

	return &vgsext.CreateVolumeGroupSnapshotResponse{
		SnapshotGroupID: volGroup.ID,
		Snapshots:       snapsList,
		CreationTime:    int64CreationTime,
	}, nil
}

// DeleteVolumeGroupSnapshot deletes a volume group snapshot
func (s *Service) DeleteVolumeGroupSnapshot(ctx context.Context, request *vgsext.DeleteVolumeGroupSnapshotRequest) (*vgsext.DeleteVolumeGroupSnapshotResponse, error) {
	log.Infof("DeleteVolumeGroupSnapshot called with req: %v", request)

	snapshotGroupID := request.GetSnapshotGroupID()
	if snapshotGroupID == "" {
		return nil, status.Error(codes.InvalidArgument, "snapshot group ID is required")
	}

	// Parse the snapshot group ID to extract array ID
	// Format: <groupID>/<arrayID>/<protocol> or just <groupID>
	parts := strings.Split(snapshotGroupID, "/")
	groupID := parts[0]
	var arrayID string

	if len(parts) >= 2 {
		arrayID = parts[1]
	} else {
		// Use default array if no array ID in the snapshot group ID
		arrayID = s.DefaultArray().GlobalID
	}

	arr, ok := s.Arrays()[arrayID]
	if !ok {
		return nil, status.Errorf(codes.InvalidArgument, "cannot find array with ID %s", arrayID)
	}

	// Get the volume group to verify it exists
	vg, err := arr.GetClient().GetVolumeGroup(ctx, groupID)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); ok && apiError.NotFound() {
			// Already deleted, return success for idempotency
			log.Infof("Volume group snapshot %s not found, assuming already deleted", groupID)
			return &vgsext.DeleteVolumeGroupSnapshotResponse{}, nil
		}
		return nil, status.Errorf(codes.Internal, "error getting volume group: %s", err.Error())
	}

	// Delete all snapshots in the volume group first
	for _, vol := range vg.Volumes {
		_, err := arr.GetClient().DeleteSnapshot(ctx, nil, vol.ID)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); ok && apiError.NotFound() {
				continue // Snapshot already deleted
			}
			log.Warnf("Error deleting snapshot %s: %s", vol.ID, err.Error())
		}
	}

	// Delete the volume group
	_, err = arr.GetClient().DeleteVolumeGroup(ctx, groupID)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); ok && apiError.NotFound() {
			return &vgsext.DeleteVolumeGroupSnapshotResponse{}, nil
		}
		return nil, status.Errorf(codes.Internal, "error deleting volume group: %s", err.Error())
	}

	log.Infof("Successfully deleted volume group snapshot %s", groupID)
	return &vgsext.DeleteVolumeGroupSnapshotResponse{}, nil
}

// ProbeController probes the VGS controller service
func (s *Service) VGSProbeController(ctx context.Context, request *vgsext.ProbeControllerRequest) (*vgsext.ProbeControllerResponse, error) {
	log.Debug("VGSProbeController called")

	return &vgsext.ProbeControllerResponse{
		Name:          identifiers.Name,
		VendorVersion: core.SemVer,
		Manifest:      identifiers.Manifest,
	}, nil
}

// validateCreateVGSRequest validates the create volume group snapshot request
func validateCreateVGSRequest(request *vgsext.CreateVolumeGroupSnapshotRequest) error {
	if request.Name == "" {
		err := status.Error(codes.InvalidArgument, "CreateVolumeGroupSnapshotRequest needs Name to be set")
		log.Errorf("Error from validateCreateVGSRequest: %v ", err)
		return err
	}

	// Name must be less than 28 chars, because we name snapshots with -<index>, and index can at most be 3 chars
	if len(request.Name) > 27 {
		err := status.Errorf(codes.InvalidArgument, "Requested name %s longer than 27 character max", request.Name)
		log.Errorf("Error from validateCreateVGSRequest: %v ", err)
		return err
	}

	if len(request.SourceVolumeIDs) == 0 {
		err := status.Errorf(codes.InvalidArgument, "Source volumes are not present")
		log.Errorf("Error from validateCreateVGSRequest: %v ", err)
		return err
	}

	return nil
}

// CSI Native GroupControllerServer Implementation

// CreateVolumeGroupSnapshot implements the CSI native CreateVolumeGroupSnapshot RPC
func (s *Service) CSICreateVolumeGroupSnapshot(ctx context.Context, req *csi.CreateVolumeGroupSnapshotRequest) (*csi.CreateVolumeGroupSnapshotResponse, error) {
	log.Infof("CSICreateVolumeGroupSnapshot called with req: %v", req)

	name := req.GetName()
	if name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}

	sourceVolumeIDs := req.GetSourceVolumeIds()
	if len(sourceVolumeIDs) == 0 {
		return nil, status.Error(codes.InvalidArgument, "source volume IDs are required")
	}

	// Parse the first volume ID to get the array ID
	volumeHandle, err := array.ParseVolumeID(ctx, sourceVolumeIDs[0], s.DefaultArray(), nil)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "failed to parse volume ID: %s", err.Error())
	}

	arrayID := volumeHandle.LocalArrayGlobalID
	arr, ok := s.Arrays()[arrayID]
	if !ok {
		return nil, status.Errorf(codes.InvalidArgument, "cannot find array with ID %s", arrayID)
	}

	// Extract local volume UUIDs
	var sourceVols []string
	for _, volID := range sourceVolumeIDs {
		parts := strings.Split(volID, "/")
		sourceVols = append(sourceVols, parts[0])
	}

	// Create or get volume group
	var existingVgID string
	gotVg, err := arr.GetClient().GetVolumeGroupByName(ctx, name)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.NotFound()) {
			return nil, status.Errorf(codes.Internal, "error getting volume group by name: %s", err.Error())
		}
	}

	if gotVg.ID != "" {
		existingVgID = gotVg.ID
		_, err := arr.GetClient().AddMembersToVolumeGroup(ctx, &gopowerstore.VolumeGroupMembers{VolumeIDs: sourceVols}, existingVgID)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
				return nil, status.Errorf(codes.Internal, "error adding volume group members: %s", err.Error())
			}
		}
	} else {
		vgParams := gopowerstore.VolumeGroupCreate{
			Name:      name,
			VolumeIDs: sourceVols,
		}
		resp, err := arr.GetClient().CreateVolumeGroup(ctx, &vgParams)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
				return nil, status.Errorf(codes.Internal, "error creating volume group: %s", err.Error())
			}
		}
		if resp.ID != "" {
			existingVgID = resp.ID
		}
	}

	if existingVgID == "" {
		return nil, status.Error(codes.Internal, "failed to create or find volume group")
	}

	// Create the volume group snapshot
	reqParams := gopowerstore.VolumeGroupSnapshotCreate{Name: name}
	resp, err := arr.GetClient().CreateVolumeGroupSnapshot(ctx, existingVgID, &reqParams)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
			return nil, status.Errorf(codes.Internal, "error creating volume group snapshot: %s", err.Error())
		}
	}

	volGroup, err := arr.GetClient().GetVolumeGroup(ctx, resp.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "error getting volume group snapshot: %s", err.Error())
	}

	creationTime := timestamppb.Now()
	if volGroup.CreationTimeStamp != "" {
		if t, err := time.Parse(time.RFC3339, volGroup.CreationTimeStamp); err == nil {
			creationTime = timestamppb.New(t)
		}
	}

	// Build the response snapshots
	var snapshots []*csi.Snapshot
	for i, v := range volGroup.Volumes {
		readyToUse := v.State == VGSStateReady
		snapshots = append(snapshots, &csi.Snapshot{
			SizeBytes:      v.Size,
			SnapshotId:     v.ID + "/" + arrayID + "/scsi",
			SourceVolumeId: sourceVolumeIDs[i%len(sourceVolumeIDs)],
			CreationTime:   creationTime,
			ReadyToUse:     readyToUse,
			GroupSnapshotId: volGroup.ID + "/" + arrayID,
		})
	}

	return &csi.CreateVolumeGroupSnapshotResponse{
		GroupSnapshot: &csi.VolumeGroupSnapshot{
			GroupSnapshotId: volGroup.ID + "/" + arrayID,
			Snapshots:       snapshots,
			CreationTime:    creationTime,
			ReadyToUse:      true,
		},
	}, nil
}

// DeleteVolumeGroupSnapshot implements the CSI native DeleteVolumeGroupSnapshot RPC
func (s *Service) CSIDeleteVolumeGroupSnapshot(ctx context.Context, req *csi.DeleteVolumeGroupSnapshotRequest) (*csi.DeleteVolumeGroupSnapshotResponse, error) {
	log.Infof("CSIDeleteVolumeGroupSnapshot called with req: %v", req)

	groupSnapshotID := req.GetGroupSnapshotId()
	if groupSnapshotID == "" {
		return nil, status.Error(codes.InvalidArgument, "group snapshot ID is required")
	}

	// Parse the group snapshot ID
	parts := strings.Split(groupSnapshotID, "/")
	groupID := parts[0]
	var arrayID string

	if len(parts) >= 2 {
		arrayID = parts[1]
	} else {
		arrayID = s.DefaultArray().GlobalID
	}

	arr, ok := s.Arrays()[arrayID]
	if !ok {
		return nil, status.Errorf(codes.InvalidArgument, "cannot find array with ID %s", arrayID)
	}

	// Get the volume group
	vg, err := arr.GetClient().GetVolumeGroup(ctx, groupID)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); ok && apiError.NotFound() {
			return &csi.DeleteVolumeGroupSnapshotResponse{}, nil
		}
		return nil, status.Errorf(codes.Internal, "error getting volume group: %s", err.Error())
	}

	// Delete all snapshots in the volume group
	for _, vol := range vg.Volumes {
		_, err := arr.GetClient().DeleteSnapshot(ctx, nil, vol.ID)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); ok && apiError.NotFound() {
				continue
			}
			log.Warnf("Error deleting snapshot %s: %s", vol.ID, err.Error())
		}
	}

	// Delete the volume group
	_, err = arr.GetClient().DeleteVolumeGroup(ctx, groupID)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); ok && apiError.NotFound() {
			return &csi.DeleteVolumeGroupSnapshotResponse{}, nil
		}
		return nil, status.Errorf(codes.Internal, "error deleting volume group: %s", err.Error())
	}

	return &csi.DeleteVolumeGroupSnapshotResponse{}, nil
}

// GetVolumeGroupSnapshot implements the CSI native GetVolumeGroupSnapshot RPC
func (s *Service) GetVolumeGroupSnapshot(ctx context.Context, req *csi.GetVolumeGroupSnapshotRequest) (*csi.GetVolumeGroupSnapshotResponse, error) {
	log.Infof("GetVolumeGroupSnapshot called with req: %v", req)

	groupSnapshotID := req.GetGroupSnapshotId()
	if groupSnapshotID == "" {
		return nil, status.Error(codes.InvalidArgument, "group snapshot ID is required")
	}

	// Parse the group snapshot ID
	parts := strings.Split(groupSnapshotID, "/")
	groupID := parts[0]
	var arrayID string

	if len(parts) >= 2 {
		arrayID = parts[1]
	} else {
		arrayID = s.DefaultArray().GlobalID
	}

	arr, ok := s.Arrays()[arrayID]
	if !ok {
		return nil, status.Errorf(codes.InvalidArgument, "cannot find array with ID %s", arrayID)
	}

	// Get the volume group
	vg, err := arr.GetClient().GetVolumeGroup(ctx, groupID)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); ok && apiError.NotFound() {
			return nil, status.Errorf(codes.NotFound, "volume group snapshot %s not found", groupID)
		}
		return nil, status.Errorf(codes.Internal, "error getting volume group: %s", err.Error())
	}

	creationTime := timestamppb.Now()
	if vg.CreationTimeStamp != "" {
		if t, err := time.Parse(time.RFC3339, vg.CreationTimeStamp); err == nil {
			creationTime = timestamppb.New(t)
		}
	}

	// Build the response snapshots
	var snapshots []*csi.Snapshot
	for _, v := range vg.Volumes {
		readyToUse := v.State == VGSStateReady
		sourceVolumeID := ""
		if v.ProtectionData.SourceID != "" {
			sourceVolumeID = v.ProtectionData.SourceID + "/" + arrayID + "/scsi"
		}
		snapshots = append(snapshots, &csi.Snapshot{
			SizeBytes:       v.Size,
			SnapshotId:      v.ID + "/" + arrayID + "/scsi",
			SourceVolumeId:  sourceVolumeID,
			CreationTime:    creationTime,
			ReadyToUse:      readyToUse,
			GroupSnapshotId: groupSnapshotID,
		})
	}

	return &csi.GetVolumeGroupSnapshotResponse{
		GroupSnapshot: &csi.VolumeGroupSnapshot{
			GroupSnapshotId: groupSnapshotID,
			Snapshots:       snapshots,
			CreationTime:    creationTime,
			ReadyToUse:      true,
		},
	}, nil
}
