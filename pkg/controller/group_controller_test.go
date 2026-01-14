/*
 *
 * Copyright © 2024 Dell Inc. or its subsidiaries. All Rights Reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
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
	"net/http"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/dell/gopowerstore"
	"github.com/dell/gopowerstore/api"
	ginkgo "github.com/onsi/ginkgo"
	gomega "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
)

var _ = ginkgo.Describe("GroupController", func() {
	ginkgo.BeforeEach(func() {
		setVariables()
	})

	ginkgo.Describe("calling GroupControllerGetCapabilities()", func() {
		ginkgo.When("getting group controller capabilities", func() {
			ginkgo.It("should return CREATE_DELETE_GET_VOLUME_GROUP_SNAPSHOT capability", func() {
				req := &csi.GroupControllerGetCapabilitiesRequest{}
				res, err := ctrlSvc.GroupControllerGetCapabilities(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
				gomega.Expect(res.Capabilities).To(gomega.HaveLen(1))
				gomega.Expect(res.Capabilities[0].GetRpc().GetType()).To(
					gomega.Equal(csi.GroupControllerServiceCapability_RPC_CREATE_DELETE_GET_VOLUME_GROUP_SNAPSHOT))
			})
		})
	})

	ginkgo.Describe("calling CreateVolumeGroupSnapshot() CSI Standard", func() {
		ginkgo.When("creating volume group snapshot successfully", func() {
			ginkgo.It("should create volume group snapshot with valid member volumes", func() {
				clientMock.On("GetVolumeGroupByName", mock.Anything, validGroupName).
					Return(gopowerstore.VolumeGroup{ID: validGroupID, ProtectionPolicyID: validPolicyID}, nil)
				clientMock.On("AddMembersToVolumeGroup",
					mock.Anything,
					mock.AnythingOfType("*gopowerstore.VolumeGroupMembers"),
					validGroupID).
					Return(gopowerstore.EmptyResponse(""), nil)
				clientMock.On("CreateVolumeGroupSnapshot", mock.Anything, validGroupID, mock.Anything).
					Return(gopowerstore.CreateResponse{ID: validGroupID}, nil)
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                 validGroupID,
						ProtectionPolicyID: validPolicyID,
						Volumes: []gopowerstore.Volume{
							{
								ID:    validBaseVolID,
								Name:  "snap-vol-1",
								State: StateReady,
								Size:  validVolSize,
								ProtectionData: gopowerstore.ProtectionData{
									SourceID: validBaseVolID,
								},
							},
						},
						CreationTimeStamp: "2024-01-15T10:30:00Z",
					}, nil)

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := &csi.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIds: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
				gomega.Expect(res.GroupSnapshot).ToNot(gomega.BeNil())
				gomega.Expect(res.GroupSnapshot.GroupSnapshotId).To(gomega.Equal(validGroupID))
			})

			ginkgo.It("should create volume group snapshot when no existing volume group", func() {
				clientMock.On("GetVolumeGroupByName", mock.Anything, validGroupName).
					Return(gopowerstore.VolumeGroup{}, nil)
				clientMock.On("GetVolumeGroupsByVolumeID", mock.Anything, validBaseVolID).
					Return(gopowerstore.VolumeGroups{}, nil)
				createGroupRequest := &gopowerstore.VolumeGroupCreate{
					Name:      validGroupName,
					VolumeIDs: []string{validBaseVolID},
				}
				clientMock.On("CreateVolumeGroup", mock.Anything, createGroupRequest).
					Return(gopowerstore.CreateResponse{ID: validGroupID}, nil)
				clientMock.On("CreateVolumeGroupSnapshot", mock.Anything, validGroupID, mock.Anything).
					Return(gopowerstore.CreateResponse{ID: validGroupID}, nil)
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                 validGroupID,
						ProtectionPolicyID: validPolicyID,
						Volumes: []gopowerstore.Volume{
							{
								ID:    validBaseVolID,
								Name:  "snap-vol-1",
								State: StateReady,
								Size:  validVolSize,
								ProtectionData: gopowerstore.ProtectionData{
									SourceID: validBaseVolID,
								},
							},
						},
						CreationTimeStamp: "2024-01-15T10:30:00Z",
					}, nil)

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := &csi.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIds: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
				gomega.Expect(res.GroupSnapshot).ToNot(gomega.BeNil())
				gomega.Expect(res.GroupSnapshot.GroupSnapshotId).To(gomega.Equal(validGroupID))
			})
		})

		ginkgo.When("request validation fails", func() {
			ginkgo.It("should fail when name is empty", func() {
				req := &csi.CreateVolumeGroupSnapshotRequest{
					SourceVolumeIds: []string{validBaseVolID + "/" + firstValidID + "/scsi"},
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).ToNot(gomega.BeNil())
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("Name"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("should fail when name is longer than 27 characters", func() {
				req := &csi.CreateVolumeGroupSnapshotRequest{
					Name:            "this-name-is-way-too-long-for-vgs",
					SourceVolumeIds: []string{validBaseVolID + "/" + firstValidID + "/scsi"},
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).ToNot(gomega.BeNil())
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("27 character"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("should fail when source volumes are not provided", func() {
				req := &csi.CreateVolumeGroupSnapshotRequest{
					Name: validGroupName,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).ToNot(gomega.BeNil())
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("Source volumes"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})

		ginkgo.When("volume group snapshot already exists", func() {
			ginkgo.It("should return existing snapshot (idempotency)", func() {
				clientMock.On("GetVolumeGroupByName", mock.Anything, validGroupName).
					Return(gopowerstore.VolumeGroup{ID: validGroupID, ProtectionPolicyID: validPolicyID}, nil)
				clientMock.On("AddMembersToVolumeGroup",
					mock.Anything,
					mock.AnythingOfType("*gopowerstore.VolumeGroupMembers"),
					validGroupID).
					Return(gopowerstore.EmptyResponse(""), gopowerstore.APIError{
						ErrorMsg: &api.ErrorMsg{
							StatusCode: http.StatusUnprocessableEntity,
							Message:    "Volume already exists in volume group",
						},
					})
				clientMock.On("CreateVolumeGroupSnapshot", mock.Anything, validGroupID, mock.Anything).
					Return(gopowerstore.CreateResponse{ID: validGroupID}, gopowerstore.APIError{
						ErrorMsg: &api.ErrorMsg{
							StatusCode: http.StatusUnprocessableEntity,
							Message:    "Snapshot already exists",
						},
					})
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                 validGroupID,
						ProtectionPolicyID: validPolicyID,
						Volumes: []gopowerstore.Volume{
							{
								ID:    validBaseVolID,
								Name:  "snap-vol-1",
								State: StateReady,
								Size:  validVolSize,
								ProtectionData: gopowerstore.ProtectionData{
									SourceID: validBaseVolID,
								},
							},
						},
						CreationTimeStamp: "2024-01-15T10:30:00Z",
					}, nil)

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := &csi.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIds: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
				gomega.Expect(res.GroupSnapshot.GroupSnapshotId).To(gomega.Equal(validGroupID))
			})
		})

		ginkgo.When("API errors occur", func() {
			ginkgo.It("should fail when GetVolumeGroupByName returns error", func() {
				clientMock.On("GetVolumeGroupByName", mock.Anything, validGroupName).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewAPIError())

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := &csi.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIds: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).ToNot(gomega.BeNil())
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("Error getting volume group by name"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})
	})

	ginkgo.Describe("calling DeleteVolumeGroupSnapshot()", func() {
		ginkgo.When("deleting volume group snapshot successfully", func() {
			ginkgo.It("should delete an existing volume group snapshot", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                 validGroupID,
						ProtectionPolicyID: validPolicyID,
						Volumes:            []gopowerstore.Volume{},
					}, nil)
				clientMock.On("DeleteVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.EmptyResponse(""), nil)

				req := &csi.DeleteVolumeGroupSnapshotRequest{
					GroupSnapshotId: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.DeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
			})
		})

		ginkgo.When("request validation fails", func() {
			ginkgo.It("should fail when group_snapshot_id is empty", func() {
				req := &csi.DeleteVolumeGroupSnapshotRequest{
					GroupSnapshotId: "",
				}
				res, err := ctrlSvc.DeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).ToNot(gomega.BeNil())
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("group_snapshot_id"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})

		ginkgo.When("volume group snapshot not found", func() {
			ginkgo.It("should succeed (idempotent delete)", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.APIError{
						ErrorMsg: &api.ErrorMsg{
							StatusCode: http.StatusNotFound,
						},
					})

				req := &csi.DeleteVolumeGroupSnapshotRequest{
					GroupSnapshotId: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.DeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
			})
		})

		ginkgo.When("idempotent delete when already deleted", func() {
			ginkgo.It("should succeed when DeleteVolumeGroup returns not found", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                 validGroupID,
						ProtectionPolicyID: validPolicyID,
					}, nil)
				clientMock.On("DeleteVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.EmptyResponse(""), gopowerstore.APIError{
						ErrorMsg: &api.ErrorMsg{
							StatusCode: http.StatusNotFound,
						},
					})

				req := &csi.DeleteVolumeGroupSnapshotRequest{
					GroupSnapshotId: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.DeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
			})
		})

		ginkgo.When("API errors occur", func() {
			ginkgo.It("should fail when DeleteVolumeGroup returns internal error", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                 validGroupID,
						ProtectionPolicyID: validPolicyID,
					}, nil)
				clientMock.On("DeleteVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.EmptyResponse(""), gopowerstore.APIError{
						ErrorMsg: &api.ErrorMsg{
							StatusCode: http.StatusInternalServerError,
							Message:    "Internal server error",
						},
					})

				req := &csi.DeleteVolumeGroupSnapshotRequest{
					GroupSnapshotId: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.DeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).ToNot(gomega.BeNil())
				gomega.Expect(res).To(gomega.BeNil())
			})
		})
	})

	ginkgo.Describe("calling GetVolumeGroupSnapshot()", func() {
		ginkgo.When("getting volume group snapshot successfully", func() {
			ginkgo.It("should return the volume group snapshot details", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                 validGroupID,
						Name:               validGroupName,
						ProtectionPolicyID: validPolicyID,
						Volumes: []gopowerstore.Volume{
							{
								ID:    validBaseVolID,
								Name:  "snap-vol-1",
								State: StateReady,
								Size:  validVolSize,
								ProtectionData: gopowerstore.ProtectionData{
									SourceID: validBaseVolID,
								},
							},
						},
						CreationTimeStamp: "2024-01-15T10:30:00Z",
					}, nil)

				req := &csi.GetVolumeGroupSnapshotRequest{
					GroupSnapshotId: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.GetVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
				gomega.Expect(res.GroupSnapshot).ToNot(gomega.BeNil())
				gomega.Expect(res.GroupSnapshot.GroupSnapshotId).To(gomega.Equal(validGroupID))
			})
		})

		ginkgo.When("request validation fails", func() {
			ginkgo.It("should fail when group_snapshot_id is empty", func() {
				req := &csi.GetVolumeGroupSnapshotRequest{
					GroupSnapshotId: "",
				}
				res, err := ctrlSvc.GetVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).ToNot(gomega.BeNil())
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("group_snapshot_id"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})

		ginkgo.When("volume group snapshot not found", func() {
			ginkgo.It("should return not found error", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.APIError{
						ErrorMsg: &api.ErrorMsg{
							StatusCode: http.StatusNotFound,
						},
					})

				req := &csi.GetVolumeGroupSnapshotRequest{
					GroupSnapshotId: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.GetVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).ToNot(gomega.BeNil())
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("not found"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})

		ginkgo.When("array not found", func() {
			ginkgo.It("should return error for invalid array ID", func() {
				req := &csi.GetVolumeGroupSnapshotRequest{
					GroupSnapshotId: validGroupID + "/invalid-array-id",
				}
				res, err := ctrlSvc.GetVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).ToNot(gomega.BeNil())
				gomega.Expect(res).To(gomega.BeNil())
			})
		})
	})
})
