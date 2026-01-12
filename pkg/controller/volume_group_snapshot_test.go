/*
 *
 * Copyright © 2022-2024 Dell Inc. or its subsidiaries. All Rights Reserved.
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

	"github.com/container-storage-interface/spec/lib/go/csi"
	vgsext "github.com/dell/dell-csi-extensions/volumeGroupSnapshot"
	"github.com/dell/gopowerstore"
	ginkgo "github.com/onsi/ginkgo"
	gomega "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
)

const (
	vgsStateReady = "Ready"
)

var _ = ginkgo.Describe("VolumeGroupSnapshot", func() {
	ginkgo.BeforeEach(func() {
		setVariables()
	})

	ginkgo.Describe("calling CreateVolumeGroupSnapshot()", func() {
		ginkgo.When("should create volume group snapshot successfully", func() {
			ginkgo.It("valid member volumes are present", func() {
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
						Volumes:            []gopowerstore.Volume{{ID: validBaseVolID, State: vgsStateReady}},
					}, nil)

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := vgsext.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIDs: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), &req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res.SnapshotGroupID).To(gomega.Equal(validGroupID))
			})

			ginkgo.It("there is no existing volume group", func() {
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
						Volumes:            []gopowerstore.Volume{{ID: validBaseVolID, State: vgsStateReady}},
					}, nil)

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := vgsext.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIDs: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), &req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res.SnapshotGroupID).To(gomega.Equal(validGroupID))
			})
		})

		ginkgo.When("should not create volume group snapshot with invalid request", func() {
			ginkgo.It("volume group name is empty in the request", func() {
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), &vgsext.CreateVolumeGroupSnapshotRequest{})

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("Name to be set"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("volume group name length is greater than 27 in the request", func() {
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), &vgsext.CreateVolumeGroupSnapshotRequest{
					Name: "1234561111111111111111111112",
				})

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("longer than 27 character max"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("source volumes are not present in the request", func() {
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), &vgsext.CreateVolumeGroupSnapshotRequest{
					Name: validGroupName,
				})

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("Source volumes are not present"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})

		ginkgo.When("should not create volume group snapshot", func() {
			ginkgo.It("get volume group by name fails", func() {
				clientMock.On("GetVolumeGroupByName", mock.Anything, validGroupName).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewAPIError())

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := vgsext.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIDs: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), &req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("Error getting volume group by name"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("add members to volume group fails", func() {
				clientMock.On("GetVolumeGroupByName", mock.Anything, validGroupName).
					Return(gopowerstore.VolumeGroup{ID: validGroupID}, nil)
				clientMock.On("AddMembersToVolumeGroup",
					mock.Anything,
					mock.AnythingOfType("*gopowerstore.VolumeGroupMembers"),
					validGroupID).
					Return(gopowerstore.EmptyResponse(""), gopowerstore.NewNotFoundError())

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := vgsext.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIDs: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), &req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("Error adding volume group members"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("get volume group by ID fails", func() {
				clientMock.On("GetVolumeGroupByName", mock.Anything, validGroupName).
					Return(gopowerstore.VolumeGroup{}, nil)
				clientMock.On("GetVolumeGroupsByVolumeID", mock.Anything, validBaseVolID).
					Return(gopowerstore.VolumeGroups{}, gopowerstore.NewAPIError())

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := vgsext.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIDs: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), &req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("Error getting volume group by volume ID"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("create volume group fails", func() {
				clientMock.On("GetVolumeGroupByName", mock.Anything, validGroupName).
					Return(gopowerstore.VolumeGroup{}, nil)
				clientMock.On("GetVolumeGroupsByVolumeID", mock.Anything, validBaseVolID).
					Return(gopowerstore.VolumeGroups{}, nil)
				createGroupRequest := &gopowerstore.VolumeGroupCreate{
					Name:      validGroupName,
					VolumeIDs: []string{validBaseVolID},
				}
				clientMock.On("CreateVolumeGroup", mock.Anything, createGroupRequest).
					Return(gopowerstore.CreateResponse{ID: validGroupID}, gopowerstore.NewNotFoundError())

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := vgsext.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIDs: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), &req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("Error creating volume group"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("create volume group snapshot fails", func() {
				clientMock.On("GetVolumeGroupByName", mock.Anything, validGroupName).
					Return(gopowerstore.VolumeGroup{}, nil)
				clientMock.On("GetVolumeGroupsByVolumeID", mock.Anything, validBaseVolID).
					Return(gopowerstore.VolumeGroups{VolumeGroup: []gopowerstore.VolumeGroup{{ID: validGroupID, ProtectionPolicyID: validPolicyID}}}, nil)
				clientMock.On("AddMembersToVolumeGroup",
					mock.Anything,
					mock.AnythingOfType("*gopowerstore.VolumeGroupMembers"),
					validGroupID).
					Return(gopowerstore.EmptyResponse(""), nil)
				clientMock.On("CreateVolumeGroupSnapshot", mock.Anything, validGroupID, mock.Anything).
					Return(gopowerstore.CreateResponse{}, gopowerstore.NewNotFoundError())

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := vgsext.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIDs: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), &req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("Error creating volume group snapshot"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("get volume group fails", func() {
				clientMock.On("GetVolumeGroupByName", mock.Anything, validGroupName).
					Return(gopowerstore.VolumeGroup{}, nil)
				clientMock.On("GetVolumeGroupsByVolumeID", mock.Anything, validBaseVolID).
					Return(gopowerstore.VolumeGroups{VolumeGroup: []gopowerstore.VolumeGroup{{ID: validGroupID, ProtectionPolicyID: validPolicyID}}}, nil)
				clientMock.On("AddMembersToVolumeGroup",
					mock.Anything,
					mock.AnythingOfType("*gopowerstore.VolumeGroupMembers"),
					validGroupID).
					Return(gopowerstore.EmptyResponse(""), nil)
				clientMock.On("CreateVolumeGroupSnapshot", mock.Anything, validGroupID, mock.Anything).
					Return(gopowerstore.CreateResponse{ID: validGroupID}, nil)
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewNotFoundError())

				var sourceVols []string
				sourceVols = append(sourceVols, validBaseVolID+"/"+firstValidID+"/scsi")
				req := vgsext.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIDs: sourceVols,
				}
				res, err := ctrlSvc.CreateVolumeGroupSnapshot(context.Background(), &req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("Error getting volume group snapshot"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})
	})

	ginkgo.Describe("calling DeleteVolumeGroupSnapshot()", func() {
		ginkgo.When("delete volume group snapshot successfully", func() {
			ginkgo.It("should delete existing volume group snapshot", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:      validGroupID,
						Volumes: []gopowerstore.Volume{{ID: validBaseVolID}},
					}, nil)
				clientMock.On("DeleteSnapshot", mock.Anything, mock.Anything, validBaseVolID).
					Return(gopowerstore.EmptyResponse(""), nil)
				clientMock.On("DeleteVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.EmptyResponse(""), nil)

				req := &vgsext.DeleteVolumeGroupSnapshotRequest{
					SnapshotGroupID: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.DeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
			})

			ginkgo.It("should succeed when volume group already deleted (idempotency)", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewNotFoundError())

				req := &vgsext.DeleteVolumeGroupSnapshotRequest{
					SnapshotGroupID: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.DeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
			})
		})

		ginkgo.When("should not delete volume group snapshot with invalid request", func() {
			ginkgo.It("snapshot group ID is empty", func() {
				req := &vgsext.DeleteVolumeGroupSnapshotRequest{
					SnapshotGroupID: "",
				}
				res, err := ctrlSvc.DeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("snapshot group ID is required"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("array not found", func() {
				req := &vgsext.DeleteVolumeGroupSnapshotRequest{
					SnapshotGroupID: validGroupID + "/invalid-array-id",
				}
				res, err := ctrlSvc.DeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("cannot find array"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})

		ginkgo.When("should handle errors during deletion", func() {
			ginkgo.It("get volume group fails with internal error", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewAPIError())

				req := &vgsext.DeleteVolumeGroupSnapshotRequest{
					SnapshotGroupID: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.DeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("error getting volume group"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("delete volume group fails", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:      validGroupID,
						Volumes: []gopowerstore.Volume{},
					}, nil)
				clientMock.On("DeleteVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.EmptyResponse(""), gopowerstore.NewAPIError())

				req := &vgsext.DeleteVolumeGroupSnapshotRequest{
					SnapshotGroupID: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.DeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("error deleting volume group"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})
	})

	ginkgo.Describe("calling VGSProbeController()", func() {
		ginkgo.When("probe controller is called", func() {
			ginkgo.It("should return driver info successfully", func() {
				req := &vgsext.ProbeControllerRequest{}
				res, err := ctrlSvc.VGSProbeController(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
				gomega.Expect(res.Name).To(gomega.Equal("csi-powerstore.dellemc.com"))
			})
		})
	})

	// CSI Native GroupController Tests
	ginkgo.Describe("calling CSI native GroupControllerGetCapabilities()", func() {
		ginkgo.When("capabilities are requested", func() {
			ginkgo.It("should return CREATE_DELETE_GET_VOLUME_GROUP_SNAPSHOT capability", func() {
				req := &csi.GroupControllerGetCapabilitiesRequest{}
				res, err := ctrlSvc.GroupControllerGetCapabilities(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
				gomega.Expect(len(res.Capabilities)).To(gomega.BeNumerically(">", 0))
			})
		})
	})

	ginkgo.Describe("calling CSI native GetVolumeGroupSnapshot()", func() {
		ginkgo.When("get volume group snapshot successfully", func() {
			ginkgo.It("should return volume group snapshot info", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:      validGroupID,
						Volumes: []gopowerstore.Volume{{ID: validBaseVolID, State: vgsStateReady, Size: validVolSize}},
					}, nil)

				req := &csi.GetVolumeGroupSnapshotRequest{
					GroupSnapshotId: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.GetVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
				gomega.Expect(res.GroupSnapshot.GroupSnapshotId).To(gomega.Equal(validGroupID + "/" + firstValidID))
			})
		})

		ginkgo.When("should handle errors", func() {
			ginkgo.It("should return error when group snapshot ID is empty", func() {
				req := &csi.GetVolumeGroupSnapshotRequest{
					GroupSnapshotId: "",
				}
				res, err := ctrlSvc.GetVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("group snapshot ID is required"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("should return not found when volume group does not exist", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewNotFoundError())

				req := &csi.GetVolumeGroupSnapshotRequest{
					GroupSnapshotId: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.GetVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("not found"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})
	})

	ginkgo.Describe("calling CSI native CSICreateVolumeGroupSnapshot()", func() {
		ginkgo.When("create volume group snapshot successfully", func() {
			ginkgo.It("should create with valid parameters", func() {
				clientMock.On("GetVolumeGroupByName", mock.Anything, validGroupName).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewNotFoundError())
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
						ID:      validGroupID,
						Volumes: []gopowerstore.Volume{{ID: validBaseVolID, State: vgsStateReady, Size: validVolSize}},
					}, nil)

				req := &csi.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIds: []string{validBaseVolID + "/" + firstValidID + "/scsi"},
				}
				res, err := ctrlSvc.CSICreateVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
				gomega.Expect(res.GroupSnapshot).ToNot(gomega.BeNil())
			})
		})

		ginkgo.When("should handle invalid requests", func() {
			ginkgo.It("should return error when name is empty", func() {
				req := &csi.CreateVolumeGroupSnapshotRequest{
					Name:            "",
					SourceVolumeIds: []string{validBlockVolumeID},
				}
				res, err := ctrlSvc.CSICreateVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("name is required"))
				gomega.Expect(res).To(gomega.BeNil())
			})

			ginkgo.It("should return error when source volume IDs are empty", func() {
				req := &csi.CreateVolumeGroupSnapshotRequest{
					Name:            validGroupName,
					SourceVolumeIds: []string{},
				}
				res, err := ctrlSvc.CSICreateVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("source volume IDs are required"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})
	})

	ginkgo.Describe("calling CSI native CSIDeleteVolumeGroupSnapshot()", func() {
		ginkgo.When("delete volume group snapshot successfully", func() {
			ginkgo.It("should delete existing volume group snapshot", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:      validGroupID,
						Volumes: []gopowerstore.Volume{{ID: validBaseVolID}},
					}, nil)
				clientMock.On("DeleteSnapshot", mock.Anything, mock.Anything, validBaseVolID).
					Return(gopowerstore.EmptyResponse(""), nil)
				clientMock.On("DeleteVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.EmptyResponse(""), nil)

				req := &csi.DeleteVolumeGroupSnapshotRequest{
					GroupSnapshotId: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.CSIDeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
			})

			ginkgo.It("should succeed when already deleted (idempotency)", func() {
				clientMock.On("GetVolumeGroup", mock.Anything, validGroupID).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewNotFoundError())

				req := &csi.DeleteVolumeGroupSnapshotRequest{
					GroupSnapshotId: validGroupID + "/" + firstValidID,
				}
				res, err := ctrlSvc.CSIDeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).To(gomega.BeNil())
				gomega.Expect(res).ToNot(gomega.BeNil())
			})
		})

		ginkgo.When("should handle invalid requests", func() {
			ginkgo.It("should return error when group snapshot ID is empty", func() {
				req := &csi.DeleteVolumeGroupSnapshotRequest{
					GroupSnapshotId: "",
				}
				res, err := ctrlSvc.CSIDeleteVolumeGroupSnapshot(context.Background(), req)

				gomega.Expect(err).Error()
				gomega.Expect(err.Error()).To(gomega.ContainSubstring("group snapshot ID is required"))
				gomega.Expect(res).To(gomega.BeNil())
			})
		})
	})
})
