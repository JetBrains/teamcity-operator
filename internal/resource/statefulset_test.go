package resource

import (
	"fmt"
	"strings"

	. "git.jetbrains.team/tch/teamcity-operator/api/v1beta1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/assert"
	"golang.org/x/exp/slices"
	v1 "k8s.io/api/apps/v1"
	v12 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

var _ = Describe("StatefulSet", func() {
	Context("TeamCity with minimal configuration", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {})
		})
		It("sets a name and namespace", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			statefulSet := stsObject.(*v1.StatefulSet)
			Expect(statefulSet.Name).To(Equal(mainNodeName))
			Expect(statefulSet.Namespace).To(Equal(TeamCityNamespace))
		})
		It("adds default labels", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			statefulSet := stsObject.(*v1.StatefulSet)

			labels := statefulSet.Labels
			Expect(labels["app.kubernetes.io/name"]).To(Equal(Instance.Name))
			Expect(labels["app.kubernetes.io/component"]).To(Equal("teamcity-server"))
			Expect(labels["app.kubernetes.io/part-of"]).To(Equal("teamcity"))
		})
		It("adds the correct label selector", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			statefulSet := stsObject.(*v1.StatefulSet)

			labels := statefulSet.Spec.Selector.MatchLabels
			Expect(labels["app.kubernetes.io/name"]).To(Equal(Instance.Name))
			Expect(labels["app.kubernetes.io/component"]).To(Equal("teamcity-server"))
			Expect(labels["app.kubernetes.io/part-of"]).To(Equal("teamcity"))
		})
		It("sets required resources requests for container", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			expected := v12.ResourceRequirements{
				Requests: v12.ResourceList{
					"cpu":    builder.Instance.Spec.MainNode.Spec.Requests["cpu"],
					"memory": builder.Instance.Spec.MainNode.Spec.Requests["memory"],
				},
				Limits: nil,
			}
			actual := statefulSet.Spec.Template.Spec.Containers[0].Resources
			Expect(actual).To(Equal(expected))
		})
		It("does not set a container lifecycle to let the image handle SIGTERM gracefully", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			Expect(statefulSet.Spec.Template.Spec.Containers[0].Lifecycle).To(BeNil())
		})
		It("sets termination grace period long enough for a graceful server stop", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			Expect(*statefulSet.Spec.Template.Spec.TerminationGracePeriodSeconds).To(Equal(int64(90)))
		})
		It("calculates and provides env vars correctly", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			xmxValue := XmxValueCalculator(xmxPercentage, builder.Instance.Spec.MainNode.Spec.Requests.Memory().Value())
			datadirPath := Instance.DataDirPath()
			nodeName := Instance.Spec.MainNode.Name

			dataPath := v12.EnvVar{
				Name:  "TEAMCITY_DATA_PATH",
				Value: datadirPath,
			}

			podName := v12.EnvVar{
				Name: "POD_NAME",
				ValueFrom: &v12.EnvVarSource{
					FieldRef: &v12.ObjectFieldSelector{
						FieldPath: "metadata.name",
					},
				},
			}

			podNamespace := v12.EnvVar{
				Name: "POD_NAMESPACE",
				ValueFrom: &v12.EnvVarSource{
					FieldRef: &v12.ObjectFieldSelector{
						FieldPath: "metadata.namespace",
					},
				},
			}

			logsPath := v12.EnvVar{
				Name:  "TEAMCITY_LOGS_PATH",
				Value: fmt.Sprintf("%s/logs/%s", datadirPath, nodeName),
			}

			memOpts := v12.EnvVar{
				Name:  "TEAMCITY_SERVER_MEM_OPTS",
				Value: fmt.Sprintf("%s%s", "-Xmx", xmxValue),
			}

			serverOpts := v12.EnvVar{
				Name: "TEAMCITY_SERVER_OPTS",
				Value: "-XX:+HeapDumpOnOutOfMemoryError -XX:+DisableExplicitGC" +
					fmt.Sprintf(" -XX:HeapDumpPath=%s%s%s", datadirPath, "/memoryDumps/", Instance.Spec.MainNode.Name) +
					fmt.Sprintf(" -Dteamcity.server.nodeId=%s", Instance.Spec.MainNode.Name) + " -Dteamcity.server.rootURL=http://$(POD_NAME).$(POD_NAMESPACE)"}
			stopWaitTime := v12.EnvVar{
				Name:  "TEAMCITY_STOP_WAIT_TIME",
				Value: "60",
			}
			expected := append([]v12.EnvVar{}, podName, podNamespace, dataPath, logsPath, memOpts, serverOpts, stopWaitTime)
			actual := statefulSet.Spec.Template.Spec.Containers[0].Env
			envVarsAreEqual := assert.ElementsMatch(GinkgoT(), expected, actual)
			Expect(envVarsAreEqual).To(Equal(true))
		})
		It("sets the owner reference", func() {
			statefulSet := &v1.StatefulSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:      Instance.Name,
					Namespace: Instance.Namespace,
				},
			}
			Expect(DefaultStatefulSetBuilder.Update(statefulSet)).To(Succeed())
			Expect(len(statefulSet.OwnerReferences)).To(Equal(1))
			Expect(statefulSet.OwnerReferences[0].Name).To(Equal(builder.Instance.Name))
		})
		It("creates data dir volume and volume mount", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			Expect(len(statefulSet.Spec.Template.Spec.Volumes)).To(Equal(1))

			dataDirVolume := statefulSet.Spec.Template.Spec.Volumes[0]
			Expect(dataDirVolume.Name).To(Equal(dataDirPVC.VolumeMount.Name))
			Expect(dataDirVolume.PersistentVolumeClaim.ClaimName).To(Equal(dataDirPVC.Name))

			teamcityContainer := statefulSet.Spec.Template.Spec.Containers[0]
			Expect(len(teamcityContainer.VolumeMounts)).To(Equal(1))

			dataDirVolumeMount := teamcityContainer.VolumeMounts[0]
			Expect(dataDirVolumeMount.Name).To(Equal(dataDirPVC.VolumeMount.Name))
			Expect(dataDirVolumeMount.MountPath).To(Equal(dataDirPVC.VolumeMount.MountPath))
		})
	})
	Context("TeamCity with default probe endpoints", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				// Set the default readiness endpoint (as defined in kubebuilder defaults)
				teamcity.Spec.ReadinessEndpoint = v12.HTTPGetAction{
					Path:   "/healthCheck/healthy",
					Scheme: v12.URISchemeHTTP,
					Port:   intstr.FromInt32(8111),
				}
				teamcity.Spec.HealthEndpoint = v12.HTTPGetAction{
					Path:   "/healthCheck/healthy",
					Scheme: v12.URISchemeHTTP,
					Port:   intstr.FromInt32(8111),
				}
			})
		})
		It("sets liveness probe with readiness endpoint path", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)

			livenessProbe := statefulSet.Spec.Template.Spec.Containers[0].LivenessProbe
			Expect(livenessProbe.HTTPGet).NotTo(BeNil())
			Expect(livenessProbe.HTTPGet.Path).To(Equal("/healthCheck/healthy"))
			Expect(livenessProbe.HTTPGet.Port.IntVal).To(Equal(int32(8111)))
		})
		It("sets readiness probe with readiness endpoint path", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)

			readinessProbe := statefulSet.Spec.Template.Spec.Containers[0].ReadinessProbe
			Expect(readinessProbe.HTTPGet).NotTo(BeNil())
			Expect(readinessProbe.HTTPGet.Path).To(Equal("/healthCheck/healthy"))
			Expect(readinessProbe.HTTPGet.Port.IntVal).To(Equal(int32(8111)))
		})
		It("sets startup probe with health endpoint path", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)

			startupProbe := statefulSet.Spec.Template.Spec.Containers[0].StartupProbe
			Expect(startupProbe.HTTPGet).NotTo(BeNil())
			Expect(startupProbe.HTTPGet.Path).To(Equal("/healthCheck/healthy"))
			Expect(startupProbe.HTTPGet.Port.IntVal).To(Equal(int32(8111)))
		})
	})
	Context("TeamCity with init containers", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.MainNode.Spec.InitContainers = getInitContainers()
			})
		})
		It("adds init containers", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			Expect(statefulSet.Spec.Template.Spec.InitContainers).To(Equal(getInitContainers()))
		})
		It("adds init containers after update", func() {
			statefulSet := &v1.StatefulSet{
				ObjectMeta: metav1.ObjectMeta{
					Name:      Instance.Name,
					Namespace: Instance.Namespace,
				},
			}
			Expect(DefaultStatefulSetBuilder.Update(statefulSet)).To(Succeed())
			Expect(len(statefulSet.OwnerReferences)).To(Equal(1))
			Expect(statefulSet.Spec.Template.Spec.InitContainers).To(Equal(getInitContainers()))
		})
	})
	Context("TeamCity with database properties", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.DatabaseSecret = getDatabaseSecret()
			})

		})
		It("mounts database secret correctly", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)

			envVars := statefulSet.Spec.Template.Spec.Containers[0].Env

			dbUserIdx := slices.IndexFunc(envVars, func(v v12.EnvVar) bool { return v.Name == "TEAMCITY_DB_USER" })
			Expect(envVars[dbUserIdx].ValueFrom.SecretKeyRef.LocalObjectReference).To(Equal(v12.LocalObjectReference{Name: Instance.Spec.DatabaseSecret.Secret}))
			Expect(envVars[dbUserIdx].ValueFrom.SecretKeyRef.Key).To(Equal("connectionProperties.user"))

			dbPasswordIdx := slices.IndexFunc(envVars, func(v v12.EnvVar) bool { return v.Name == "TEAMCITY_DB_PASSWORD" })
			Expect(envVars[dbPasswordIdx].ValueFrom.SecretKeyRef.LocalObjectReference).To(Equal(v12.LocalObjectReference{Name: Instance.Spec.DatabaseSecret.Secret}))
			Expect(envVars[dbPasswordIdx].ValueFrom.SecretKeyRef.Key).To(Equal("connectionProperties.password"))

			dbURLIdx := slices.IndexFunc(envVars, func(v v12.EnvVar) bool { return v.Name == "TEAMCITY_DB_URL" })
			Expect(envVars[dbURLIdx].ValueFrom.SecretKeyRef.LocalObjectReference).To(Equal(v12.LocalObjectReference{Name: Instance.Spec.DatabaseSecret.Secret}))
			Expect(envVars[dbURLIdx].ValueFrom.SecretKeyRef.Key).To(Equal("connectionUrl"))
		})
	})
	Context("TeamCity with startup properties", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.StartupPropertiesConfig = getStartupConfigurations()
			})
		})
		It("sets serveropts correctly", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)

			containerEnv := statefulSet.Spec.Template.Spec.Containers[0].Env
			serverOptsEnvVarIndex := slices.IndexFunc(containerEnv, func(c v12.EnvVar) bool { return c.Name == "TEAMCITY_SERVER_OPTS" })
			serverOpts := containerEnv[serverOptsEnvVarIndex].Value
			serverOptsSplit := strings.Fields(serverOpts)
			startupConfig := getStartupConfigurations()
			startUpServerOpts := serverOptsSplit[len(serverOptsSplit)-len(startupConfig):]

			keys := SortKeysAlphabeticallyInMap(startupConfig)
			i := 0

			for _, k := range keys {
				expectedValue := fmt.Sprintf("-D%s=%s", k, startupConfig[k])
				Expect(expectedValue).To(Equal(startUpServerOpts[i]))
				i += 1
			}

		})
		It("ignores teamcity.node.data.path from startup properties when node data dir is set", func() {
			Instance.Spec.MainNode.Spec.NodeDataDirVolumeClaim = getNodeDataDirClaim("node-data-dir-" + Instance.Spec.MainNode.Name)
			Instance.Spec.StartupPropertiesConfig = map[string]string{
				"teamcity.node.data.path":      "/wrong",
				"teamcity.startup.maintenance": "false",
			}
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			containerEnv := statefulSet.Spec.Template.Spec.Containers[0].Env
			serverOptsEnvVarIndex := slices.IndexFunc(containerEnv, func(c v12.EnvVar) bool { return c.Name == "TEAMCITY_SERVER_OPTS" })
			serverOpts := containerEnv[serverOptsEnvVarIndex].Value
			Expect(serverOpts).To(ContainSubstring("-Dteamcity.node.data.path=/mnt/node-data-dir"))
			Expect(serverOpts).NotTo(ContainSubstring("/wrong"))
		})
	})
	Context("TeamCity with additional mounts", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.PersistentVolumeClaims = []CustomPersistentVolumeClaim{getAdditionalPVC()}
			})
		})
		It("sets additional volumes correctly", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)

			volumes := statefulSet.Spec.Template.Spec.Volumes
			Expect(len(volumes)).To(Equal(2))
		})
	})
	Context("TeamCity with node data dir", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.MainNode.Spec.NodeDataDirVolumeClaim = getNodeDataDirClaim("node-data-dir-" + teamcity.Spec.MainNode.Name)
			})
		})
		It("mounts per-node claim and sets JVM property", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)

			Expect(len(statefulSet.Spec.Template.Spec.Volumes)).To(Equal(2))
			nodeDataVolume := statefulSet.Spec.Template.Spec.Volumes[1]
			Expect(nodeDataVolume.Name).To(Equal("node-data-dir"))
			Expect(nodeDataVolume.PersistentVolumeClaim.ClaimName).To(Equal("node-data-dir-" + Instance.Spec.MainNode.Name))

			container := statefulSet.Spec.Template.Spec.Containers[0]
			Expect(len(container.VolumeMounts)).To(Equal(2))
			Expect(container.VolumeMounts[1].MountPath).To(Equal("/mnt/node-data-dir"))

			serverOptsEnvVarIndex := slices.IndexFunc(container.Env, func(c v12.EnvVar) bool { return c.Name == "TEAMCITY_SERVER_OPTS" })
			Expect(container.Env[serverOptsEnvVarIndex].Value).To(ContainSubstring("-Dteamcity.node.data.path=/mnt/node-data-dir"))
		})
		It("mounts existingClaim name when set", func() {
			Instance.Spec.MainNode.Spec.NodeDataDirVolumeClaim = &CustomPersistentVolumeClaim{
				Name:          "existing-main-claim",
				ExistingClaim: true,
				VolumeMount: v12.VolumeMount{
					Name:      "node-data-dir",
					MountPath: "/mnt/node-data-dir",
				},
			}
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			Expect(statefulSet.Spec.Template.Spec.Volumes[1].PersistentVolumeClaim.ClaimName).To(Equal("existing-main-claim"))
			serverOptsEnvVarIndex := slices.IndexFunc(statefulSet.Spec.Template.Spec.Containers[0].Env, func(c v12.EnvVar) bool { return c.Name == "TEAMCITY_SERVER_OPTS" })
			Expect(statefulSet.Spec.Template.Spec.Containers[0].Env[serverOptsEnvVarIndex].Value).To(ContainSubstring("-Dteamcity.node.data.path=/mnt/node-data-dir"))
		})
	})
	Context("TeamCity with custom volumes", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.SecondaryNodes = []Node{getSecondaryNode()}
				teamcity.Spec.Volumes = []TeamCityVolume{
					getConfigMapVolume(),
					getUnmountedSecretVolume(),
				}
				teamcity.Spec.SecondaryNodes[0].Spec.Volumes = []TeamCityVolume{getCsiVolume()}
			})
		})
		It("mounts volumes that target all nodes and preserves the mount options", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			Expect(DefaultStatefulSetBuilder.Update(stsObject)).To(Succeed())
			statefulSet := stsObject.(*v1.StatefulSet)

			volumeNames := volumeNamesOf(statefulSet)
			Expect(volumeNames).To(ContainElement("extra-config"))

			container := statefulSet.Spec.Template.Spec.Containers[0]
			mount := mountByName(container, "extra-config")
			Expect(mount).NotTo(BeNil())
			Expect(mount.MountPath).To(Equal("/mnt/extra-config"))
			Expect(mount.ReadOnly).To(BeTrue())
		})
		It("defines a volume without mounting it when mount is omitted", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			Expect(DefaultStatefulSetBuilder.Update(stsObject)).To(Succeed())
			statefulSet := stsObject.(*v1.StatefulSet)

			Expect(volumeNamesOf(statefulSet)).To(ContainElement("git-key"))
			Expect(mountByName(statefulSet.Spec.Template.Spec.Containers[0], "git-key")).To(BeNil())
		})
		It("skips volumes declared on another node", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			Expect(DefaultStatefulSetBuilder.Update(stsObject)).To(Succeed())
			statefulSet := stsObject.(*v1.StatefulSet)

			Expect(volumeNamesOf(statefulSet)).NotTo(ContainElement("database-secret"))
			Expect(mountByName(statefulSet.Spec.Template.Spec.Containers[0], "database-secret")).To(BeNil())
		})
	})
	Context("TeamCity with a different ConfigMap per node", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.SecondaryNodes = []Node{getSecondaryNode()}
				teamcity.Spec.MainNode.Spec.Volumes = []TeamCityVolume{
					getNamedConfigMapVolume("nodeconfig", "tc-config-main", "/mnt/nodeconfig"),
				}
				teamcity.Spec.SecondaryNodes[0].Spec.Volumes = []TeamCityVolume{
					getNamedConfigMapVolume("nodeconfig", "tc-config-secondary", "/mnt/nodeconfig"),
				}
			})
		})
		It("gives each node its own ConfigMap behind a shared volume name and path", func() {
			mainObj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			Expect(DefaultStatefulSetBuilder.Update(mainObj[0])).To(Succeed())
			mainSts := mainObj[0].(*v1.StatefulSet)

			secondaryObj, err := DefaultSecondaryStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			Expect(DefaultSecondaryStatefulSetBuilder.Update(secondaryObj[0])).To(Succeed())
			secondarySts := secondaryObj[0].(*v1.StatefulSet)

			Expect(configMapNameOf(mainSts, "nodeconfig")).To(Equal("tc-config-main"))
			Expect(configMapNameOf(secondarySts, "nodeconfig")).To(Equal("tc-config-secondary"))

			Expect(mountByName(mainSts.Spec.Template.Spec.Containers[0], "nodeconfig").MountPath).
				To(Equal("/mnt/nodeconfig"))
			Expect(mountByName(secondarySts.Spec.Template.Spec.Containers[0], "nodeconfig").MountPath).
				To(Equal("/mnt/nodeconfig"))
		})
	})
	Context("TeamCity with per-node persistent volume claims", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.MainNode.Spec.PersistentVolumeClaims = []CustomPersistentVolumeClaim{
					getNodePVC("git-cache-main-node", "gp3"),
				}
			})
		})
		It("mounts the node's own claim", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			Expect(DefaultStatefulSetBuilder.Update(stsObject)).To(Succeed())
			statefulSet := stsObject.(*v1.StatefulSet)

			var gitCacheVolume *v12.Volume
			for i := range statefulSet.Spec.Template.Spec.Volumes {
				if statefulSet.Spec.Template.Spec.Volumes[i].Name == "git-cache" {
					gitCacheVolume = &statefulSet.Spec.Template.Spec.Volumes[i]
				}
			}
			Expect(gitCacheVolume).NotTo(BeNil())
			Expect(gitCacheVolume.PersistentVolumeClaim.ClaimName).To(Equal("git-cache-main-node"))

			mount := mountByName(statefulSet.Spec.Template.Spec.Containers[0], "git-cache")
			Expect(mount).NotTo(BeNil())
			Expect(mount.MountPath).To(Equal("/mnt/git-cache"))
		})
		It("does not set the node data path property", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			Expect(DefaultStatefulSetBuilder.Update(stsObject)).To(Succeed())
			statefulSet := stsObject.(*v1.StatefulSet)
			container := statefulSet.Spec.Template.Spec.Containers[0]
			serverOptsEnvVarIndex := slices.IndexFunc(container.Env, func(c v12.EnvVar) bool { return c.Name == "TEAMCITY_SERVER_OPTS" })
			Expect(container.Env[serverOptsEnvVarIndex].Value).NotTo(ContainSubstring("teamcity.node.data.path"))
		})
	})
	Context("TeamCity without node data dir remains unchanged", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {})
		})
		It("does not set node data path or extra volume", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			Expect(len(statefulSet.Spec.Template.Spec.Volumes)).To(Equal(1))
			container := statefulSet.Spec.Template.Spec.Containers[0]
			serverOptsEnvVarIndex := slices.IndexFunc(container.Env, func(c v12.EnvVar) bool { return c.Name == "TEAMCITY_SERVER_OPTS" })
			Expect(container.Env[serverOptsEnvVarIndex].Value).NotTo(ContainSubstring("teamcity.node.data.path"))
		})
	})
	Context("TeamCity with node selector", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.MainNode.Spec.NodeSelector = getNodeSelector()
			})
		})
		It("sets node selector terms correctly", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			Expect(statefulSet.Spec.Template.Spec.NodeSelector).To(Equal(getNodeSelector()))
		})
	})
	Context("TeamCity with tolerations", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.MainNode.Spec.Tolerations = getTolerations()
			})
		})
		It("sets tolerations correctly", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			Expect(statefulSet.Spec.Template.Spec.Tolerations).To(Equal(getTolerations()))
		})
	})
	Context("TeamCity with priority class name", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.MainNode.Spec.PriorityClassName = getPriorityClassName()
			})
		})
		It("sets priority class name correctly", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			Expect(statefulSet.Spec.Template.Spec.PriorityClassName).To(Equal(getPriorityClassName()))
		})
	})
	Context("TeamCity with topology spread constraints", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.MainNode.Spec.TopologySpreadConstraints = getTopologySpreadConstraints()
			})
		})
		It("sets topology spread constraints correctly", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			Expect(statefulSet.Spec.Template.Spec.TopologySpreadConstraints).To(Equal(getTopologySpreadConstraints()))
		})
	})
	Context("TeamCity with affinity", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.MainNode.Spec.Affinity = getAffinity()
			})
		})
		It("sets affinity correctly", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			affinity := statefulSet.Spec.Template.Spec.Affinity
			Expect(affinity.NodeAffinity).NotTo(Equal(nil))
			nodeSelectorTerms := affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
			Expect(len(nodeSelectorTerms)).To(Equal(1))
			Expect(nodeSelectorTerms[0].MatchExpressions[0].Key).To(Equal("some-key"))
			Expect(len(nodeSelectorTerms[0].MatchExpressions[0].Values)).To(Equal(1))
			Expect(nodeSelectorTerms[0].MatchExpressions[0].Values[0]).To(Equal("some-value"))

		})
	})

	Context("TeamCity with custom labels", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Labels = getLabels()
			})
		})
		It("sets labels correctly in StatefulSet spec", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)

			statefulSetLabels := statefulSet.Labels
			expectedLabels := getLabels()
			Expect(statefulSetLabels["foo"]).To(Equal(expectedLabels["foo"]))
			Expect(statefulSetLabels["teamcity"]).To(Equal(expectedLabels["teamcity"]))
		})
		It("does not allow a label with existing key to override default label", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)

			statefulSetLabels := statefulSet.Labels
			providedLabels := getLabels()
			Expect(statefulSetLabels["app.kubernetes.io/name"]).ToNot(Equal(providedLabels["app.kubernetes.io/name"]))
		})
	})
	Context("TeamCity with service account", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.ServiceAccount = getServiceAccount()
			})
		})
		It("sets serviceaccount name in StatefulSet spec", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)

			serviceAccountName := statefulSet.Spec.Template.Spec.ServiceAccountName
			Expect(serviceAccountName).To(Equal(Instance.Spec.ServiceAccount.Name))
		})
	})
	Context("TeamCity with extra env variables", func() {
		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.MainNode.Spec.Env = getExtraNodeEnvVars()
			})
		})
		It("sets node env variables correctly (literal values and valueFrom)", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)
			env := statefulSet.Spec.Template.Spec.Containers[0].Env

			for _, expected := range Instance.Spec.MainNode.Spec.Env {
				idx := slices.IndexFunc(env, func(c v12.EnvVar) bool { return c.Name == expected.Name })
				Expect(idx).To(BeNumerically(">=", 0), "env variable %q should be present", expected.Name)
				Expect(env[idx]).To(Equal(expected))
			}
		})
	})

	Context("TeamCity with a custom stop wait time", func() {
		const stopWaitTimeSeconds = int64(450)

		BeforeEach(func() {
			BeforeEachBuild(func(teamcity *TeamCity) {
				teamcity.Spec.StopWaitTimeSeconds = stopWaitTimeSeconds
			})
		})
		It("injects the stop wait as TEAMCITY_STOP_WAIT_TIME", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			env := stsObject.(*v1.StatefulSet).Spec.Template.Spec.Containers[0].Env

			idx := slices.IndexFunc(env, func(c v12.EnvVar) bool { return c.Name == "TEAMCITY_STOP_WAIT_TIME" })
			Expect(idx).To(BeNumerically(">=", 0))
			Expect(env[idx].Value).To(Equal(fmt.Sprintf("%d", stopWaitTimeSeconds)))
		})
		It("derives the termination grace period from the stop wait", func() {
			obj, err := DefaultStatefulSetBuilder.BuildObjectList()
			Expect(err).NotTo(HaveOccurred())
			stsObject := obj[0]
			err = DefaultStatefulSetBuilder.Update(stsObject)
			Expect(err).NotTo(HaveOccurred())
			statefulSet := stsObject.(*v1.StatefulSet)

			Expect(*statefulSet.Spec.Template.Spec.TerminationGracePeriodSeconds).
				To(Equal(stopWaitTimeSeconds + teamcityTerminationGraceBufferSeconds))
		})
	})
})
