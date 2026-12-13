package main

// Knowledge base used by the coverage engine.
//
// Every time a field is decoded (and implemented in format/ or a parser),
// add it here too so the coverage report reflects real progress. Keep this file
// in sync with docs/BINARY_FORMAT.md.
//
// Levels (see scan.go): a validated *structure* makes bytes at least "framed";
// a field whose *meaning* is validated against ground truth is "decoded"; a
// meaning that is only probable is "probable". Never mark "decoded" on the sole
// basis of a structure. Hypothesis ids (H-xxx) refer to data/HYPOTHESES.md.

// Confidence of a known property hash.
const (
	Probable  = levelProbable // value pattern understood, semantics not cross-validated
	Confirmed = levelDecoded  // semantics validated against ground truth
)

type knownHash struct {
	Name       string
	Confidence level
}

// knownHashes maps a u32 property hash (the hash of a 0x22 / 0x23 / 0x26 /
// 0x1A / 0x1B / 0x1E operation of the property stream, H-302) to its meaning.
//
// Pass 1 (decision D-1): "decoded" is reserved for names cross-checked against
// ground truth (slots H-101, HealthRatio, 0xD13DA88D) and for the semantics the
// analyzer already parses and that pass 1 did not contradict. Every other name
// from data/hashes.csv is "probable"; names marked "uncertain" there are not
// used. Meanings contradicted by pass 1 (D-3) were downgraded and renamed.
var knownHashes = map[uint32]knownHash{
	// Semantics parsed by dissect listeners, not contradicted by pass 1.
	0xDC9B9407: {"ReplayUserName (PlayerViewModel)", Confirmed},
	0xE40B26A9: {"SmallPortrait (attacker operator swap, H-120)", Confirmed},
	0xCA9998AF: {"LocationName (spawn point)", Confirmed},
	0xC9EF071F: {"TimerInSeconds (countdown, s)", Confirmed},
	0x8BE53459: {"BackgroundColor (match feedback, H-120)", Confirmed},
	0xD958C8A9: {"~InteractionTimeLeftText (defuser timer)", Confirmed},
	0x804FDAEC: {"MatchScore (scoreboard score)", Confirmed},
	0x9DB1D21C: {"MatchKills (scoreboard kills)", Confirmed},
	0x9E7F734D: {"MatchAssists (scoreboard assists)", Confirmed},
	0xDE96CA77: {"AmmoInWeapon (ammo block, H-120)", Confirmed},
	0x85CC855F: {"InventoryItemDetailViewModel (weapon init block)", Confirmed},
	0x219E95DE: {"AmmoIcon (H-120)", Confirmed},
	0x653E26DD: {"IsAmmoCritical (H-120)", Confirmed},

	// Kill / killfeed operations (channels 1 and 3 of 0x0BDD8FA9, H-306).
	0xBA3C13D9: {"KillerName", Confirmed},
	0x700F19AC: {"VictimName", Confirmed},
	0x4EA45BC3: {"IsHeadshot", Confirmed},
	0xD13DA88D: {"KillerCasterColor (kill: killer team + 1)", Confirmed}, // validated 220/220 (D-3)
	0x3187B853: {"VictimCasterColor (kill: victim team + 1)", Confirmed},
	0x65DD6CF8: {"WeaponIcon (kill canonical weapon hash, H-120)", Confirmed},
	0x56B4E07A: {"kill: DBNO knocker team", Confirmed},
	0xD241FB6C: {"kill: DBNO finisher team", Confirmed},
	0x8F0292B5: {"kill: reserved (always 0)", Confirmed},
	0x37BF3E90: {"TickerLogType (kill-type marker, H-120)", Confirmed},
	0x0B64ADA5: {"BackgroundCasterColor (kill: reserved, always 0)", Confirmed},
	0x6C463718: {"TimerInMilliseconds (countdown, ms; not elapsed time, H-113)", Probable},
	0x2219EC10: {"StartSlideUp (kill: sub-stream flag)", Confirmed},
	0x5BC4BC84: {"TickerItemState (H-113)", Probable},
	0xEDB81094: {"kill: extra enum A", Probable},
	0x694D0B82: {"kill: extra enum B", Probable},
	// D-3 corrections: these are not team / damage / range / hit zone.
	0x70DE98C1: {"KillerColor (not team + 1)", Probable},
	0x507B2E78: {"VictimColor (not team + 1)", Probable},
	0xFB9DBF08: {"HealthRatio (Health / MaxHealth)", Confirmed}, // ex "killRange", 852/854
	0xC9527BDD: {"PreviousHealthRatio", Probable},               // ex "killDamage"
	0xA5F688E7: {"PlayerLifeState", Confirmed},                  // 0 alive .. 4 dead (H-321, H-323 validated)
	0x41B24805: {"Index", Probable},                             // ex "cumulative kill count"
	0x7F29E296: {"Duration", Probable},                          // ex "DBNO marker", always 5.0
	0xF32D7DF5: {"StartAnimation", Probable},                    // ex "DBNO finish flag"
	0x790009E3: {"Message", Probable},                           // localized-string id
	0xC470472F: {"KillCount", Probable},

	// Ammo (H-104): AmmoLeft is the reserve, TotalAmmo drops by one per shot.
	0x29C80A40: {"TotalAmmo", Probable},
	0x3E6D5B6D: {"AmmoLeft", Probable},
	0xAA4BBC34: {"MagazineCount", Probable},
	0x0A44F556: {"MagazineSize", Probable},
	0x4FBDD114: {"Ammo", Probable},
	0x44186B66: {"Count", Probable},

	// Per-entity catalogue (pass 0 guesses, renamed by pass 1/3 when a name exists).
	0xA374F4B6: {"entity tick / sequence counter", Probable},
	0xA80080B0: {"CanDisplayReticle (H-120)", Probable},
	0xD373835C: {"ProgressRatio", Probable},
	0x54E5D055: {"RefillRatio", Probable},
	0xC13FD73B: {"IsEquipped", Probable},
	0xC1406A0D: {"Angle", Probable},
	0x0AD3AA3E: {"UniqueID", Probable},
	0x6252FDFF: {"State", Probable},
	0x2477AC66: {"EquippedWeaponType", Probable},
	0xEC0D4FF6: {"BatteryProgressRatio (H-120)", Probable},
	0xD48DDCA4: {"CanFire", Probable},
	0xA436B096: {"animation lerp", Probable},
	0x88BE9E0E: {"session item id", Probable},
	0xAFB7ACBC: {"IsSelectedEvent (sub-stream presence marker)", Probable},
	0xD55F88F8: {"IsReloading", Probable},
	0x78B46D4F: {"IsAiming", Probable},
	0x4E254E7C: {"FrontTexture (H-120)", Probable},

	// Names from data/hashes.csv, status "probable" (H-100, H-102..H-108).
	0xB5F44CC8: {"CooldownRatio", Probable},
	0x9B814FCB: {"ResourceProgressRatio", Probable},
	0xEB28D56F: {"ActiveReticleType", Probable},
	0x5B35A4C7: {"OverlayType", Probable},
	0x104B8E5C: {"ResourceStatus", Probable},
	0x5438EED9: {"IsConnecting", Probable},
	0xB23048FE: {"HasCooldown", Probable},
	0x8485355B: {"DroneState", Probable},
	0x01820DFD: {"IsDeployed", Probable},
	0x05ABF5B3: {"IsInfinite", Probable},
	0x7300948E: {"IsActive", Probable},
	0x1A8B9A95: {"IsAvailable", Probable},
	0x5016F6EB: {"ActiveReticle", Probable},
	0x2E4CD7C7: {"CooldownStatus", Probable},
	0x8801B1A6: {"ObservedOperatorIcon", Probable},
	0x9A52D8F5: {"IsRefilling", Probable},
	0x831A1DF8: {"IsCritical", Probable},
	0x133AE83C: {"HasGauge", Probable},
	0xDC43B23E: {"MaxAmmo", Probable},
	0xEB7FA3E9: {"DefuserInteractionProgress", Probable},
	0x9787C28F: {"GadgetType", Probable},
	0x09CAAEDE: {"IsOwner", Probable},
	0xC43218CC: {"SelectedWeaponType", Probable},
	0x457AEBA0: {"GadgetName", Probable},
	0xC9762625: {"Health", Confirmed}, // PlayerLifeViewModel (H-320, H-321)
	0x9E86393A: {"IsVisible", Probable},
	0x30EF638D: {"IsPrimaryWeapon", Probable},
	0x4CF6B9B5: {"IsSelected", Probable},
	0x3D4324F5: {"IsLethal", Probable},
	0x57034B6C: {"GrenadeType", Probable},
	0x55F8688D: {"HasDefuser", Confirmed}, // Forge widget-binding verified
	0xF3944B39: {"HideAmmoLeft", Probable},
	0xE9068CE5: {"DefuserInteractionType", Probable},
	0x484CB451: {"InteractionText", Probable},
	0xF5DD782A: {"WeaponReticleType", Probable},
	0x4A6A6FB3: {"IsAttacker", Probable},
	0x82FAC0D0: {"IsLegendary", Probable},
	0x725D9CCD: {"MatchDeaths", Confirmed}, // +1 at PlayerLifeState -> 4: 173/174 (H-323)
	0x7242F48D: {"CurrentOperatorIcon", Probable},
	0x8F18CC63: {"OperatorName", Probable},
	0x72A64911: {"MaxHealth", Confirmed}, // HealthRatio = Health/MaxHealth (pass 1, 852/854)
	0xE5D5FDCC: {"IsBlinking", Probable},
	0x50A168D0: {"IsDisabled", Probable},
	0x2CECF817: {"Type", Probable},
	0x94D35E2C: {"HasCounter", Probable},
	0xEA0CE4E7: {"HasDuration", Probable},
	0x0F5C6611: {"DeployedCount", Probable},
	0x0AE4FE76: {"VoteState", Probable},
	0x11B51A34: {"ScanCooldown", Probable},
	0x2847E85B: {"ObservedPlayerName", Probable},
	0xA9A2612E: {"TeamColor", Probable},
	0x3308E6AF: {"CanInteract", Probable},
	0x18FCD47D: {"PlayerPlatform", Probable},
	0xAB241D84: {"MatchPlacementLabel", Probable},
	0xD21DB7B6: {"PlayerSlotType", Confirmed}, // Forge widget-binding verified
	0xF4F41083: {"MatchPlacement", Probable},
	0x2C5859B4: {"IsBot", Probable},
	0x36B8CEE7: {"PlatformPlayerID", Probable},
	0x3E633AE3: {"IsBlocked", Probable},
	0x49B9C705: {"ProfileType", Probable},
	0x6C4335CA: {"HasLeft", Confirmed}, // Forge widget-binding verified
	0x7BF1ACFE: {"UsesNickname", Probable},
	0x87B26BAF: {"SquadStatus", Probable},
	0xAADC3D32: {"ResultType", Probable},
	0xB5D53960: {"BanState", Probable},
	0x76064063: {"DroneDeployedCount", Probable},
	0x3D35120B: {"IsEnemy", Probable},
	0x9F305CD3: {"MaxCount", Probable},
	0xA2CFA3C2: {"DroneCount", Probable},
	0xC5A686E5: {"Icon", Probable},
	0xE105AAA9: {"IsDeployable", Probable},
	0xD34F09BB: {"TimerState", Probable},
	0xF2E1E039: {"Height", Probable},
	0xF0AE3B1B: {"IsAimed", Probable},
	0x5B4093CD: {"ActiveMarkers", Probable},
	0x1127D6B3: {"IsElite", Probable},
	0x17525B9E: {"MaxTier", Probable},
	0x46A751AF: {"CurrentTier", Probable},
	0xA24D3709: {"IsCooking", Probable},
	0xEE3FCD0D: {"IsReady", Probable},
	0x08F439FF: {"IsDefuserStarted", Probable},
	0xA06FEEB9: {"ScanProgressRatio", Probable},
	0xB4AF9BBE: {"OperatorIcon", Probable},
	0xCEFCC5F5: {"PlayersVoteCount", Probable},
	0xEAF7576F: {"Title", Probable},
	0xF62AA42C: {"VotingType", Probable},
	0x30D2D709: {"DeviceState", Probable},
	0x63A6A169: {"TotalCookingTime", Probable},
	0xE3BA4741: {"CookingTime", Probable},
	0x7ECDBC7D: {"GadgetIcon", Probable},
	0xDCE9C4BC: {"IsInteracting", Probable},
	0x9CE0E389: {"GameModeType", Probable},
	0x67FBCFDA: {"ScanChargesAvailable", Probable},
	0x29F229E0: {"WallMaxCount", Probable},
	0x4E640825: {"CurrentRoundIndex", Probable},
	0x5AD5B3B8: {"DroneMaxCount", Probable},
	0xA7E8EB9D: {"Location", Probable},
	0xD01DD053: {"IsShieldEquipped", Probable},
	0xAAA817BB: {"CanShoot", Probable},
	0xDF924EF3: {"ActiveTrapCount", Probable},
	0xE1F4B047: {"CurrentStatus", Probable},
	0xE1034947: {"IsScreenActive", Probable},
	0x16FF9C78: {"DetectionZonePosition", Probable},
	0x87C40DAC: {"DetectionZoneSize", Probable},
	0xDB303EE4: {"TriggeredTrapCount", Probable},
	0xD5ACCB53: {"TargetLocation", Probable},
	0x4FDC6133: {"ActionID", Probable},
	0x3106A3BE: {"DisplayedHealth", Probable},
	0xF1E2874C: {"IsExtended", Probable},
	0x59493B0C: {"ShellState", Probable},
	0xA2A7AB58: {"ShowTargetLocation", Probable},
	0xB8C0C92D: {"HackDistance", Probable},
	0xD88FA697: {"IsHudActive", Probable},
	0xD2C0DF13: {"MaxPreparations", Probable},
	0x33DF4ED9: {"IsRappeling", Probable},
	0x9E2E594D: {"HackedGadgetIcon", Probable},
	0xE64A7EF3: {"SelectedIndex", Probable},
	0x3F44C40B: {"HackStatus", Probable},
	0x5B23B652: {"ShieldState", Probable},
	0x596972C5: {"HackCriticalDistance", Probable},
	0x65F0F32F: {"HackedItemCount", Probable},
	0x90D07624: {"IsDroneActive", Probable},
	0xA9319941: {"HackProgressRatio", Probable},
	0xF81C1A0B: {"IsPierceable", Probable},
	0x675EC68C: {"Disclaimer", Probable},
	0xAB11F11E: {"Timer", Probable},

	// Pass 2, validated (H-220, H-320): player <-> life / stats objects and
	// the account id64 that links a player name to its pawn.
	0xC845D4EE: {"OnlinePlayerID (PlayerViewModel, = header player id, H-120)", Confirmed},
	0xC4DC5441: {"PlayerLifeVM (-> PlayerLifeViewModel)", Confirmed},
	0x389B21EB: {"PlayerStatsVM (-> PlayerStatsViewModel)", Confirmed},

	// Pass 2/4/5: PlayerLifeViewModel annexes.
	0xDAD23F01: {"MaxHealth + 20 (overheal cap)", Probable},
	0xD961FC99: {"DamageTakenEvent (hit flag, 49r/7m H-406)", Confirmed},

	// Pass 2, probable names (H-112 reference properties "...VM", H-113 value
	// properties named in the context of their class; data/hashes.csv).
	0xD67FD11E: {"PrimaryAmmoVM", Probable},
	0x16579CD1: {"GameObjectVM", Probable},
	0xD261B018: {"DronesVM", Probable},
	0xF7B590D8: {"SecondaryGadgetVM", Probable},
	0x83409903: {"SecondaryWeaponVM", Probable},
	0x2BA12793: {"PrimaryWeaponVM", Probable},
	0x302C7AA8: {"PlayersVM", Probable},
	0x50161C95: {"TeamVM", Probable},
	0x80229E37: {"OperatorVM", Probable},
	0x5C23374C: {"EffectsVM", Probable},
	0xF26A5B2C: {"MarkerDataVM", Probable},
	0xFC9154BD: {"MatchVM", Probable},
	0xFBC3463E: {"MatchTimerVM", Probable},
	0xC68869CD: {"EnemyTeamVM", Probable},
	0x667AA21D: {"LocalPlayerTeamVM", Probable},
	0x016DEE40: {"AssociatedVM", Probable},
	0x34C6389B: {"WorldWeaponVM", Probable},
	0x39E5D1E8: {"PlayerLoadoutVM", Probable},
	0x3C8A7831: {"DangerIndicatorsVM", Probable},
	0x70F8082E: {"EffectIndicatorsVM", Probable},
	0x86BA476F: {"HitIndicatorsVM", Probable},
	0xFEBFF314: {"GrenadeIndicatorsVM", Probable},
	0xA24F989A: {"SpawnedDronesVM", Probable},
	0xC7A0D64C: {"OperatorAbilityVM", Probable},
	0xCA8DC027: {"GameModeInteractionVM", Probable},
	0x49EC7D97: {"SpawnLocationVoteVM", Probable},
	0x895EF590: {"TeamSpawnLocationVoteVM", Probable},
	0x872827D8: {"ControllableCamerasVM", Probable},
	0x9DD9F75E: {"FriendlyFireFeedbackVM", Probable},
	0x326B457E: {"RoundsHistoryVM", Probable},
	0xD1D14B6E: {"OperatorBanningVM", Probable},
	0x039758B9: {"Operators", Probable},
	0x2ED0C5D7: {"Operator", Probable},
	0x22747CC0: {"Messages", Probable},
	0x1AB28332: {"OperatorInfo", Probable},
	0x29AA7AA5: {"Detail", Probable},
	0x8562838A: {"Reticle", Probable},
	0xD2328680: {"Foreground", Probable},
	0xF335B780: {"Background", Probable},
	0xEED1A8C2: {"HackingDroneInfo", Probable},
	0x2A042DC1: {"RoundsHistory", Probable},
	0x8ED4EF7A: {"SortedPlayers", Probable},
	0xC72F2AB6: {"OperatorCard", Probable},
	0x33CB7D0A: {"GameModeViewModel", Probable},
	0x49FA10B0: {"GadgetStates", Probable},
	0xE733C242: {"DroneStates", Probable},
	0x9181A950: {"GadgetStateList", Probable},
	0x7677D3C9: {"DroneStateList", Probable},
	0x13B42D95: {"WallStateList", Probable},
	0x4DDB34EE: {"Texture", Probable},
	0xFC189648: {"MidTexture", Probable},
	0xE35E9490: {"BackTexture", Probable},
	0x109F2030: {"TeamName", Probable},
	0x9729027C: {"WorldPosition", Probable},
	0x7291F53E: {"MarkerType", Probable},
	0x4E1DCAA6: {"GameModeName", Probable},
	0xDA242EFC: {"DangerIndicatorType", Probable},
	0xE97CA1C2: {"StaticReticleType", Probable},
	0xC4283015: {"MaxHackedItemCount", Probable},
	0x306896D5: {"ShowHackedGadgetIcon", Probable},
	0xE25C2191: {"ShowHackingDistance", Probable},
	0x5E5679CF: {"GrimReticleType", Probable},
	0xC6EEF0DD: {"HibanaReticleType", Probable},
	0xA684E3FC: {"IsPrimaryAmmo", Probable},
	0x6ACB69B6: {"IsEquippedEvent", Probable},
	0x7BCFAD80: {"ExtraHealthRatio", Probable},
	0xF9995E72: {"DBNOProgress", Probable},
	0x25F36D5D: {"HasHitIndicators", Probable},
	0xEA971725: {"IsInventoryReady", Probable},
	0xFF1B67B0: {"CooldownProgressRatio", Probable},
	0x00DE4B70: {"LevelProgression", Probable},

	// Pass 3/4, confirmed by Pass A (79 Y11S1 rounds, values cross-checked).
	0xD51469DA: {"BadgeIcon", Confirmed},
	0x5ECAFF18: {"HeroTeam", Confirmed},
	0x234C1E56: {"Team0Bans", Confirmed},
	0x1E2C37E6: {"Team1Bans", Confirmed},

	// Pass 3, probable names (H-120: CRC-32 verified against ViewModel class & value type).
	0x0CEF97B2: {"SmallIcon", Probable},
	0xB616D882: {"KillerOperatorIcon", Probable},
	0xD79D9D41: {"VictimOperatorIcon", Probable},
	0x7B6E4C2F: {"AltAmmoVM", Probable},
	0xCE91504C: {"DocPatchVM", Probable},
	0xC12FE397: {"DocPatchState", Probable},
	0x1378F8D7: {"RadarGadget", Probable},
	0xCC19AAE0: {"ShellLife", Probable},
	0xF604A955: {"ControllableShellA", Probable},
	0x6F0DF8EF: {"ControllableShellB", Probable},
	0x8CD53D89: {"EnemyPlayers", Probable},
	0x7B64C884: {"SelectedEnemyPlayer", Probable},
	0x17968B47: {"TeamSharedLoadoutVM", Probable},
	0xED81DB85: {"GadgetThreatIndicatorsVM", Probable},
	0x00A4B240: {"IsChatBlocked", Probable},
	0x28A0F821: {"ShootingControllerType", Probable},
	0x50CACC8F: {"MovementControllerType", Probable},
	0x86D068CA: {"IsInfiniteJump", Probable},
	0xD920DAF9: {"IsInfiniteBoost", Probable},
	0xAAF6DECE: {"RadarMarkerType", Probable},
	0x1CEE790A: {"IsInUse", Probable},
	0x89F0FBF5: {"CanUseCameras", Probable},
	0x4C7ECCFE: {"StartFadeOut", Probable},
	0xBFA23447: {"IsSwapAvailable", Probable},
	0x719514E9: {"CurrentCooldown", Probable},
	0x1CDC669A: {"OperatorWhiteIcon", Probable},
	0xF21139F9: {"WhiteOperatorIcon", Probable},
	0x79A41321: {"OperatorPortraitSmall", Probable},
	0xBCBB5310: {"Direction", Probable},
	0x290DE2E5: {"EquipState", Probable},
	0x55579A35: {"CaptureProgress", Probable},
	0x957A372B: {"CaptureState", Probable},
	0x7C23642F: {"IsTracking", Probable},
	0x7F36F0E8: {"FloorIndex", Probable},
	0x8A07681B: {"CallState", Probable},
	0xC0E56557: {"TotalPlayers", Probable},
	0xF479288F: {"PlayerVM", Probable},
	0xE6A14C0A: {"RadarThreatIndicator", Probable},
	0x15F24065: {"FlashbangEffectDuration", Probable},
	0x1C6FDEB5: {"IsObjectiveDisplayed", Probable},
	0x719F8BAE: {"DistanceText", Probable},
	0x76A5F09A: {"ReloadCooldownRatio", Probable},
	0x7F5A56AC: {"Badges", Probable},
	// Pass 4 (H-406): literal IEEE CRC-32 HUD properties.
	// Confirmed entries validated in Pass B (>= 20 rounds / >= 3 matches across 49 Y11S4 rounds).
	0x0535B693: {"TachankaReticleType", Probable},
	0x05371E09: {"IsShowOpIconKillSwitchOn", Confirmed},
	0x05E69846: {"IsInCooldown", Probable},
	0x096A58DF: {"UnequippedEvent", Probable},
	0x0A874E5A: {"MinimapBackgroundImage", Probable},
	0x0E056DCB: {"CurrentlySelectedGadget", Probable},
	0x10C1AD60: {"WinningVoteCount", Confirmed},
	0x13287B8A: {"UbiConnectName", Confirmed},
	0x193B18AB: {"PassiveReloadProgress", Confirmed},
	0x1CE8C3FC: {"ShellLifeState", Probable},
	0x1D8F92B4: {"Tablet", Probable},
	0x1FDC0F3F: {"ClearanceLevelText", Confirmed},
	0x20434024: {"CurrentlySelectedPlayer", Probable},
	0x20A415CB: {"ShouldShowKillerIcon", Confirmed},
	0x2872C859: {"ClosedIcon", Probable},
	0x289F2C57: {"UbiConnectIcon", Confirmed},
	0x335EB177: {"GamerProfileVM", Confirmed},
	0x3A4DD1BE: {"HasCommendStreak", Confirmed},
	0x44D559DE: {"IsHackingSomething", Probable},
	0x47500ADE: {"IsChatConsentForDisplayValid", Confirmed},
	0x4766DA41: {"ShowMultiKill", Confirmed},
	0x488A15F4: {"ObservationalToolIcon", Confirmed},
	0x4A279BFD: {"IsTabletAvailable", Probable},
	0x59C8B1A6: {"PlanningPhaseStage", Confirmed},
	0x5A5DB083: {"ContainerSize", Probable},
	0x5F906197: {"UsedDrone", Probable},
	0x69CD7FA0: {"OperatorGivenName", Probable},
	0x69E42CFB: {"ObservationalToolsVM", Confirmed},
	0x832569B0: {"VideoCard", Confirmed},
	0x86F3F519: {"IsRoundBased", Confirmed},
	0x8A11F241: {"HasBeenDiscovered", Confirmed},
	0x94C60334: {"HasNoAmmoCount", Confirmed},
	0x95431EE0: {"ProjectileRefillGroup", Probable},
	0x99528BAE: {"IsRespawnPending", Probable},
	0xA1C06B06: {"ObservationalToolType", Confirmed},
	0xB16A3FC4: {"HasVictimOperatorIcon", Confirmed},
	0xB7A950DC: {"TrackablePlayers", Probable},
	0xBDB9B0EE: {"PlayerNameLoc", Confirmed},
	0xBFF50FF5: {"AmmoIncreasedEvent", Confirmed},
	0xC9D2E2A6: {"IsInDroneCatcherWarningZone", Confirmed},
	0xCF972138: {"CookingStep", Probable},
	0xD0E17A07: {"HasKillerOperatorIcon", Confirmed},
	0xD1A5E2C2: {"GyroscopeAmount", Probable},
	0xDCFF86B1: {"IsBeingHacked", Confirmed},
	0xDFDC11A2: {"HackingInstanceType", Probable},
	0xE2063A29: {"PlatformFamilyIcon", Confirmed},
	0xEA971FBE: {"ShouldShowVictimIcon", Confirmed},
	0xEF400254: {"MultiKillText", Confirmed},
	0xF436CA5F: {"IsOverdriveActivated", Probable},
	0xF799693C: {"HasSignalBeenLost", Confirmed},
	0xFE3CED6F: {"MasteryStage", Confirmed},
	// Pass 5 (H-506): net-new literal IEEE CRC-32 HUD properties (49 Y11S4 rounds).
	0x10145FEA: {"ActiveReticleTypeChangedEvent", Confirmed},
	0x27B31851: {"EquippedWeaponTypeChangedEvent", Confirmed},
	0x595E515D: {"PlatformFamilyIcons", Confirmed},
	0x80AE7750: {"TeamSharedLoadoutItemList", Confirmed},
	0x462DCD4A: {"IsReverseFriendlyFireActive", Confirmed},
	0x744ABA96: {"ChatConsentType", Confirmed},
	0xBF36DF7F: {"Team0VM", Confirmed},
	0xBEF4B548: {"Team1VM", Confirmed},
	0xBF29B310: {"Team0Role", Confirmed},
	0x82499AA0: {"Team1Role", Confirmed},
	0xA0ADB131: {"Team0RoundState", Confirmed},
	0x61236EF1: {"Team1RoundState", Confirmed},
	0xD4396D75: {"ShortPlayerNameLoc", Confirmed},
	0x443FC874: {"FearMineItems", Probable},
	0x95082C6E: {"TriggeredFearMines", Probable},
	0x857FB6C0: {"DeployedIcon", Probable},
	0xA849510B: {"ActivationCodeIcon", Probable},
	0x03C74BCE: {"ActivationCodeCount", Probable},
	0x84ECB690: {"UpdateDisplayedHealth", Probable},
	0x14C6C425: {"Result", Probable},

	// Behavioral aliases from format.HUDPropertyCatalog (H-400, probable).
	0x1227E7A1: {"~DefuserTimerRatio", Probable},
	0x38DF5F91: {"~DbnoSecondaryFlag", Probable},
	0x41645E2F: {"~ObjectiveState", Probable},
	0x60A8C6FC: {"~IsReinforcing", Probable},
	0x83D1017C: {"~TargetPlayerVM", Probable},
	0xCF8FF835: {"~IsDefuserTimerMode", Probable},
	0xD09B508A: {"~ProfileUuid", Probable},
	0xD2D4A331: {"~MatchPlants", Probable},
	0xDB2E1510: {"~ViewedDeviceVM", Probable},
	0xE5E8CAB8: {"~CountdownBeepPulse", Probable},

	// H-449 (Y11S4, 11 rounds): names from game strings, and behaviour aliases
	// ("~", no literal name) checked against the round timeline.
	0x2A16C374: {"IsPassiveReloading", Probable},
	0x9322B31F: {"IsMasteryHidden", Probable},
	0xFC462AA6: {"~IsPrepPhase (1 from the round start to the end of the 45 s preparation)", Probable},
	0xE760662E: {"~IsPrepCountdown (1 for the last 3 s of the preparation)", Probable},
	0xF9FADCDD: {"~RoundEndMessage (-1 match over, 7 match point)", Probable},
	0x54E3913D: {"~RoundHistorySegmentRounds (rounds in this round-history item's segment)", Probable},
	0xEFC2E0C4: {"~RoundHistorySegmentIndex (0-based place of the round in its segment)", Probable},

	// H-450 (Y11S4): names found by searching each hash's own view-model
	// vocabulary; the class comes from the executable functions that use the
	// hash next to known property hashes. Team0/Team1 pairs differ only in
	// that digit (checked through CRC-32 linearity).
	0x5E3A5273: {"HasUnlimitedAmmo", Probable},
	// H-450, second round: game UI identifiers (from the game data) that share a
	// word with the hash's view model, alone or joined with one common word.
	0x6B830155: {"IsLosingSignal", Probable},
	0xBCACE5ED: {"TeamSpecificGadgetVM", Probable},
	0xBF0A4D3D: {"IsInventoryWheelEnabled", Probable},
	0x8D86C8DC: {"GameModePlayerModuleVM", Probable},
	0xB508FDAD: {"AlternatePlatformFamilyIcon", Probable},
	0x9729D5B1: {"ForceResetMultiKill", Probable},
	0x8335321A: {"LegendaryCollectionIcon", Probable},
	0x0FBF04B5: {"OperatorEffectsShort", Probable},
	0x588EB1AB: {"MasteryDedicationLevel", Probable},
	0x91A3D0E9: {"MinimapFloorPlan", Probable},
	0x94A7418D: {"PreTrackablePlayers", Probable},
	// H-450 round 5: one-word edits of known names, game phrases, CRC-linearity pairs.
	0xBCD91DD5: {"DeathmarkProgressRatio", Probable},
	0xE34D47B2: {"BashIcon", Probable},
	0x343F0DBA: {"IsInAir", Probable},
	0x0B5D7B35: {"ObservationalToolCategoryType", Probable},
	0xFD613247: {"CarrierOperatorIcon", Probable},
	0x0025A246: {"PrecisionModeCharges", Probable},
	0x6A3349D8: {"PrecisionModeEnabled", Probable},
	0xF66EE3A8: {"PrecisionModeIcon", Probable},
	0xD58817FF: {"ObservationalToolGadgetVM", Probable},
	0xD5E95039: {"SupportModePlayersVM", Probable},
	0x661BC5F9: {"GameplayIngredientIndicatorsVM", Probable},
	0xF820DE67: {"WallReinforcementPoolCount", Probable},
	0x45D61198: {"IsAffectedByDSEG", Probable},
	0x3ABDC8F9: {"IsDisabledByDSEG", Probable},
	0x9D43FCA9: {"IsPrimaryWeaponAWeapon", Probable},
	0x44297856: {"IsAffectedByFlashbang", Probable},
	0xF9952909: {"IsOperatorAbilityAnAttachment", Probable},
	// H-450 round 7: words from the UI widget that reads each hash.
	0x8990C9E6: {"FireTypeAvailability", Probable},
	0xE4663AD1: {"OrientationAngleDegrees", Probable},
	0xE34527A4: {"NbDetectedEntities", Probable},
	0xF3D9CCD9: {"NbMaxDetectedEntities", Probable},
	0x18ED0A0C: {"PreparedQuantity", Probable},
	0x778C15CC: {"CylinderRadius", Probable},
	0xCDBC23D6: {"InnerCirclePercentage", Probable},
	0x81CB6303: {"PreTrackingCountdown", Probable},
	0xFE71B281: {"NbIdentifiedEntities", Probable},
	0x7AF5BDA2: {"WantedOperatorIcon", Probable},
	0x51BB5EEF: {"RandomSortedPlayersVM", Probable},
	0x52350E4D: {"PlanningPhaseSortedPlayersVM", Probable},
	0xA3703253: {"ScoreboardPlayerSortingVM", Probable},
	0x956813C5: {"NavigationDirectionType", Probable},
	0x77157480: {"PlanningScreenPhase", Probable},
	0x64E4DD94: {"OperatorPlaceOfBirth", Probable},
	0x547D6404: {"EnemyDronesDestroyedCount", Probable},
	0xC9EBA935: {"EnemyDronesDestroyedCounter", Probable},
	0x843606B5: {"CallTargetTimeSeconds", Probable},
	0x942EEA3A: {"ProjectileShootingCameraIndicatorsVM", Probable},
	0x80D18F8B: {"BulletFlyByIndicatorsVM", Probable},
	0x30AF0128: {"RoleSwapsSinceMatchStart", Probable},
	0x29BDD412: {"HasOperatorGadgetAttachment", Probable},
	0x4F60D849: {"IsObservingPlayer", Probable},
	0xCF8F9AB5: {"IsObservingObservationalTool", Probable},
	0x82175732: {"UseAsEquippedWeapon", Probable},
	0x91EDF2DC: {"IsInPartyChat", Probable},
	0x63236075: {"IsCloseToSurface", Probable},
	0xE1B8AF1F: {"IsSecondaryWeaponAWeapon", Probable},
	0xC59B724D: {"IsOperatorAbilityAWeapon", Probable},
}

// classNames: classes of HUD objects (lot root class, hash2 of reference
// operations) = crc32("<Name>ViewModel") (H-111, H-119, H-407, H-506; 84 names).
var classNames = map[uint32]string{
	0x09E48417: "MatchViewModel",
	0x0A69449F: "GadgetViewModel",
	0x12C6B1D2: "TeamViewModel",
	0x62E18AFF: "EffectsViewModel",
	0x97E85927: "PlayerViewModel",
	0xDE4B2ACA: "TextureViewModel",
	0xE02BAA0E: "WeaponViewModel",
	0xE60C3641: "LocationViewModel",
	0xBE899C9E: "EffectItemViewModel",
	0x0BE199AF: "WeaponAmmoViewModel",
	0x0E9AE64D: "GrimReticleViewModel",
	0x210073FA: "MatchTimerViewModel",
	0x22778671: "OperatorDetailViewModel",
	0x23131A68: "BlitzInteractionsViewModel",
	0x2E4E2674: "GadgetDetailViewModel",
	0x3FC6980C: "PlayerLifeViewModel",
	0x5360EEBE: "BulletproofCameraViewModel",
	0x57418949: "DangerIndicatorsViewModel",
	0x67DE8278: "GameObjectViewModel",
	0x6E365D35: "MarkerDataViewModel",
	0x7BB59F57: "PlayerLoadoutViewModel",
	0x8849C2B6: "MaverickReticleViewModel",
	0x8E43EFAE: "HibanaInteractionsViewModel",
	0x96518335: "DocInteractionsViewModel",
	0xA191A518: "PlayerStatsViewModel",
	0xC4EB30B4: "DroneInfoViewModel",
	0xF36B21B2: "DefuserInteractionViewModel",
	0xF4B8C227: "AmaruReticleViewModel",
	0xF63E74A4: "HibanaReticleViewModel",
	0xF68158C4: "WeaponReticleViewModel",
	0xFAF85FEC: "WeaponDetailViewModel",
	0xFFEE7620: "OperatorInfoViewModel",
	0x55261262: "DroneInventoryItemViewModel",
	0x597A6B9F: "GrenadeIndicatorItemViewModel",
	0x82A1EE22: "DangerIndicatorItemViewModel",
	0xC9797E72: "EffectIndicatorItemViewModel",
	0xF959C6CD: "HackingDroneInfoViewModel",
	0x68C0F2D3: "RoundsHistoryItemViewModel",
	0x47699D2B: "HudTickerItemViewModel",
	0x02C6BEEB: "HackingDroneDetailViewModel",
	0x23C1CD9D: "OperatorCardPortraitElementViewModel",
	0x426A31A4: "TeamSpawnLocationVoteViewModel",
	0x133A205E: "ControllableCameraViewModel",
	0x69642CED: "SpawnLocationVoteViewModel",
	0x6BE4022B: "OperatorBanningViewModel",
	0x79366538: "HudTickerViewModel",
	0x8BB448C3: "StaticReticleViewModel",
	0xA88D01F6: "RoundsHistoryViewModel",
	0xE639483B: "HackingDroneViewModel",
	0xA9A2B4C9: "FragGrenadeReticleViewModel",
	0x85CC855F: "InventoryItemDetailViewModel",
	0x92E76521: "GadgetLoadoutStateViewModel",
	0x3156A3FF: "GrimKawanWeaponViewModel",
	0x685A7998: "OperatorCardDetailViewModel",
	0x88EEDF38: "OperatorCardElementViewModel",
	0x4F3DD833: "FriendlyFireFeedbackViewModel",
	// Pass 3 (H-119, probable): 9 additional HUD ViewModel classes.
	0x7FC6E384: "RamInteractionsViewModel",
	0x0A5EC746: "DocPatchViewModel",
	0x3117AE4F: "RadarGadgetViewModel",
	0xA2ED1E44: "ShellLifeViewModel",
	0xEEE8334E: "ControllableShellViewModel",
	0x22C0EE4D: "HudRadarMinimapViewModel",
	0x2E4D5152: "RadarMinimapMarkerViewModel",
	0xCCFB2D68: "HudHackingGadgetViewModel",
	0x884B6FEF: "GadgetThreatIndicatorItemViewModel",
	// Pass 4 (H-407, Pass B confirmed): 3 additional HUD ViewModel classes.
	0x626B4FB9: "GamerProfileViewModel",
	0x8BBEF1A7: "TeamSharedLoadoutItemViewModel",
	0x72E235D1: "ObservationalToolsViewModel",
	// Pass 5 (H-506): 16 additional literal IEEE CRC-32 HUD ViewModel classes.
	0x1A2BABC1: "HudVersusFeedbackViewModel",
	0x13DFA51A: "PlayerSortingViewModel",
	0xC3F57132: "AttackersSharedLoadoutViewModel",
	0xBCB4DE80: "DefendersSharedLoadoutViewModel",
	0x22AB44B2: "OperatorCardBadgeDetailViewModel",
	0x05F3B9D9: "ZapperDroneInfoViewModel",
	0xB21BEC1A: "ExplosiveDroneViewModel",
	0xC099710F: "HudHackingGadgetPlayerViewModel",
	0xD970E252: "HudHackingGadgetTabletViewModel",
	0x3823400D: "DeathmarkTrackablePlayerViewModel",
	0x900B6108: "DeathmarkTrackerViewModel",
	0x2B4438E2: "FearMineViewModel",
	0xCA3CFD03: "MontagneInteractionsViewModel",
	0xC46BAFC3: "FireworksReticleViewModel",
	0x6CA528DE: "HudEGSDisruptorViewModel",
	0x9E0D06C9: "TaserShieldViewModel",
}

// classConfirmed marks HUD ViewModel classes verified in Pass B (>= 20 rounds / >= 3 matches).
var classConfirmed = map[uint32]bool{
	0x626B4FB9: true, // GamerProfileViewModel (49r/7m, H-407)
	0x8BBEF1A7: true, // TeamSharedLoadoutItemViewModel (49r/7m, H-407)
	0x72E235D1: true, // ObservationalToolsViewModel (49r/7m, H-407)
	0x1A2BABC1: true, // HudVersusFeedbackViewModel (49r/7m)
	0x13DFA51A: true, // PlayerSortingViewModel (49r/7m)
	0xC3F57132: true, // AttackersSharedLoadoutViewModel (49r/7m)
	0xBCB4DE80: true, // DefendersSharedLoadoutViewModel (49r/7m)
	0x22AB44B2: true, // OperatorCardBadgeDetailViewModel (49r/7m)
	0x05F3B9D9: true, // ZapperDroneInfoViewModel (22r/7m)
}

// slotHashes are the equipment slot keys of the player SPAWN pairs
// [value u64][slot hash u32][category u32] (H-101, H-210). The pass-0 doc values
// 0xC2C7C124 / 0x651572EE / 0x70DAB934 were wrong; 0x1DA32C08 is PrimaryGadget
// (not "OperatorGadget").
var slotHashes = map[uint32]knownHash{
	0xC2CFDC64: {"PrimaryWeapon", Confirmed},
	0x651A966E: {"MeleeWeapon", Confirmed},
	0x70D8A5B4: {"SecondaryWeapon", Confirmed},
	0x1DA32C08: {"PrimaryGadget", Confirmed},
	0x9B559835: {"Reinforcement", Confirmed},
	0xAFB455D8: {"SecondaryGadget", Confirmed},
	0x2F4A3E60: {"Drone", Probable},
	0x3991402B: {"Uniform", Probable},
	0x4EEE953C: {"OperatorCardBackground", Probable},
	0x8B142041: {"TertiaryGadget", Probable},
	0xB11FC381: {"CharacterSet", Probable},
	0xBAAD6C77: {"OperatorCardPortrait", Probable},
	0xC3CEE486: {"Headgear", Probable},
	0xE8097618: {"RappelGadget", Probable},
	// Pass 2 (H-114, probable): attachment / cosmetic keys of SPAWN pairs.
	0x486B73A0: {"Sight", Probable},
	0x94C8A274: {"Grip", Probable},
	0x9DCD3281: {"Barrel", Probable},
	0xCEFA4DB2: {"Magazine", Probable},
	0x6490DD28: {"Underbarrel", Probable},
	0xAF5106DC: {"WeaponSet", Probable},
	0x02302D3D: {"WeaponSkin", Probable},
	0x40FCADEE: {"Charm", Probable},
	0xA24BC720: {"Skin", Probable},
	0x49CE4B2E: {"Parameters", Probable},
	0xEF1C7C37: {"AnimationParameters", Probable},
	0x0D5A8D79: {"ProjectileSkin", Probable},
	0x433ED9B4: {"GadgetPropSkin", Probable},
	0x76F16CA7: {"MVPData", Probable},
	// Pass 3 (H-118, probable): 8th weapon attachment slot key.
	0x33E7DDEF: {"WeaponAttachmentSkinSet", Probable},
}

// Section hashes (pass 1 file model, H-300a) = crc32("<Name>Channel") (H-110,
// validated pass 2). The file is a prelude (one block per section) followed by
// sections [hash][a][b][u8 0][cnt][u32 0] + entries.
const (
	secRecords = 0xE3C4A520 // EntityChannel: entity records
	secProps   = 0x0BDD8FA9 // HUDChannel: property operation stream (H-301..H-306)
	secD354    = 0xD354FE63 // SoundChannel: per-entity state lists (H-307..H-309, H-330, H-331)
	sec3D6A    = 0x3D6AEEF5 // FXChannel: effect instances (H-311, H-327..H-329)
	sec35C4    = 0x35C4A4AC // ControllerChannel: one element per account (H-326)
	sec6F97    = 0x6F97875F // DecalChannel: [u32 n][n x 82][u32] (H-314)
	sec832D    = 0x832DE4EE // TimelineChannel: [u32 n][n x 57] (H-314)
	secF43A    = 0xF43A4E01 // CameraEffectChannel: [u32 n][n x 16][u32 0] (H-314)
	secC1C2    = 0xC1C2B926 // MarkerChannel: 59-byte located events (H-314)
	sec6742    = 0x67425EBE // DeferredChannel: always empty
	sec1C78    = 0x1C78F6E3 // WorldChannel: 3..7 bytes of state
)

// sectionAlias gives the channel name of each section hash (H-110).
var sectionAlias = map[uint32]string{
	secRecords: "EntityChannel",
	secProps:   "HUDChannel",
	secD354:    "SoundChannel",
	sec3D6A:    "FXChannel",
	sec35C4:    "ControllerChannel",
	sec6F97:    "DecalChannel",
	sec832D:    "TimelineChannel",
	secF43A:    "CameraEffectChannel",
	secC1C2:    "MarkerChannel",
	sec6742:    "DeferredChannel",
	sec1C78:    "WorldChannel",
}

// ---- Entity records (section 0xE3C4A520) --------------------------------

// Record archetypes (u32 0xFE8573xx, low byte).
const (
	archUpdate  = 0x60 // FC-UPDATE: [M u8] + groups (H-200)
	archSpawn   = 0x61 // SPAWN, size = 90 + 4n + 16m (H-210)
	archObj62   = 0x62 // SPAWN-like body + full transform (H-211)
	archDestroy = 0x63 // destruction, no body
)

// Entity classes = SPAWN size field (Y11S1: 494 player, 266 weapon; Y11S4:
// 478 player, 250 weapon). Prefer class hash dispatch (classPlayerHash,
// classWeaponHash, classDroneHash, classHeldHash) so parsing is season-agnostic.
const (
	classPlayer      = 494
	classPlayerY11S4 = 478
	class266         = 266
)

// listItemSize: payload size per list item type (H-203, H-204, H-502).
// Type 0x08 (40 B) is rotation-only Bone_Turret on Brava Kludge Drone.
var listItemSize = map[byte]int{0x00: 36, 0x04: 36, 0x08: 40, 0x03: 18, 0x07: 18, 0x0B: 22}

// boneHashes: list item and transform-attachment socket / bone hashes named by
// exact IEEE CRC-32 (H-205, H-115, H-121, H-502, H-509).
var boneHashes = map[uint32]string{
	// Core human skeleton & Lists L / Transform sockets (verified exact IEEE CRC-32).
	0x58988870: "LeftFoot",
	0x9B14362C: "RightFoot",
	0xB95094E1: "LeftToeBase",  // H-115, validated: 0.148 m from LeftFoot
	0x42BE0FCB: "RightToeBase", // H-115
	0xB675F36C: "LeftHand",
	0x75F94D30: "RightHand",
	0x89B93A80: "LeftForeArm", // H-121, also in Transform S&0x10 socket attachments
	0xB6C65665: "Root",        // H-121, Transform S&0x10 child socket
	0x02325860: "SOCKET_ATT_Gun3rd",
	0xDF9A0D3A: "SOCKET_ATT_Gun",
	0x6FA387E3: "SOCKET_ATT_MGHolster",
	0xFB24C4BB: "SOCKET_ATT_MGHolsterSide",
	0x8E904DC4: "SOCKET_ATT_PistolHolster",
	0x63F4F838: "Bone_Turret",
	0xDED10611: "Hips",
	0x530EC1CB: "Spine",
	0x8F39FA4E: "Spine1",
	0x1630ABF4: "Spine2",
	0x8023796D: "Neck",
	0x07C159A2: "Head",
	0xA9CEFD4A: "CameraNode",
	0xAC67F5A7: "GroundNode",
	0x7257A1AA: "RightForeArm",
	0xEB830ADA: "LeftArm",
	0x6BB3F727: "RightArm",
	0x2D4660A8: "LeftShoulder",
	0xF60647E5: "RightShoulder",
	0x176183F0: "LeftUpLeg",
	0x757F1291: "RightUpLeg",
	0x060DF401: "LeftLeg",
	0x863D09FC: "RightLeg",
	// Azami Kiba Barrier 36-bone deformable rig (Lists L type 0x00, 988/988 ordered lists).
	0x37531BE5: "Bone001", 0xAE5A4A5F: "Bone002", 0xD95D7AC9: "Bone003", 0x4739EF6A: "Bone004",
	0x303EDFFC: "Bone005", 0xA9378E46: "Bone006", 0xDE30BED0: "Bone007", 0x4E8FA341: "Bone008",
	0x398893D7: "Bone009", 0x594F1A32: "Bone010", 0x2E482AA4: "Bone011", 0xB7417B1E: "Bone012",
	0xC0464B88: "Bone013", 0x5E22DE2B: "Bone014", 0x2925EEBD: "Bone015", 0xB02CBF07: "Bone016",
	0xC72B8F91: "Bone017", 0x57949200: "Bone018", 0x2093A296: "Bone019", 0x726249F1: "Bone020",
	0x05657967: "Bone021", 0x9C6C28DD: "Bone022", 0xEB6B184B: "Bone023", 0x750F8DE8: "Bone024",
	0x0208BD7E: "Bone025", 0x9B01ECC4: "Bone026", 0xEC06DC52: "Bone027", 0x7CB9C1C3: "Bone028",
	0x0BBEF155: "Bone029", 0x6B7978B0: "Bone030", 0x1C7E4826: "Bone031", 0x8577199C: "Bone032",
	0xF270290A: "Bone033", 0x6C14BCA9: "Bone034", 0x1B138C3F: "Bone035", 0x821ADD85: "Bone036",
}

// holsterHashes: unresolved behavioral holster / mount socket hashes (probable).
var holsterHashes = map[uint32]string{
	0x88BE4F87: "~SecondaryHolsterB",
	0x83D81C2B: "~PlayerHolsterC",     // player Lists L socket (PR #6, H-441)
	0x092BA12D: "~WeaponHolderAttach", // weapon holder attach, type 0x03 (PR #6, H-441)
}

// playerDBitSize: fixed field sizes of the Y11S1 player D group (group 0x08, H-208).
// Bit 0 is [u16 n][n x u64]; bit 19 is [u32 n] n x (hash, f32); bit 1 = aim quaternion.
var playerDBitSize = map[int]int{
	1: 16, 2: 4, 3: 4, 4: 4, 5: 8, 6: 19, 7: 4, 8: 4, 9: 1, 10: 24, 11: 9,
	12: 1, 13: 4, 14: 1, 15: 1, 16: 1, 17: 1, 18: 1, 20: 8,
}

// playerDOrder: wire order of the Y11S1 player D group fields.
var playerDOrder = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 17, 18, 19, 20, 14, 15, 16}

// playerDBitSizeY11S4 / playerDOrderY11S4: shifted Y11S2-Y11S4 player D group (H-235, H-500):
// the 19-byte bit 6 of Y11S1 was removed in Y11S2, shifting bits 7..20 down to 6..19
// (bits 13, 14, 15 are written after bits 18 and 19). Y11S2 also carries bit 20 (65 B blood trace).
var (
	playerDBitSizeY11S4 = map[int]int{
		1: 16, 2: 4, 3: 4, 4: 4, 5: 8, 6: 4, 7: 4, 8: 1, 9: 24, 10: 9,
		11: 1, 12: 4, 13: 1, 14: 1, 15: 1, 16: 1, 17: 1, 19: 8, 20: 65,
	}
	playerDOrderY11S4 = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 16, 17, 18, 19, 13, 14, 15}
	playerDOrderY11S2 = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 16, 17, 18, 19, 13, 14, 15, 20}
)

// playerDBit20Hash: the bit 20 (Y11S1) / bit 19 (Y11S2-Y11S4) field is [this hash u32][f32].
const playerDBit20Hash = 0xA644FE30

// class266DTag: value size per tag of the weapon D group (H-212; Y10S4-Y11S2 vs Y11S3-Y11S4).
var class266DTag = map[byte]int{0x02: 2, 0x03: 2, 0x04: 6, 0x06: 46, 0x07: 18, 0x08: 6, 0x09: 10, 0x0A: 14}
var class266DTagY11S4 = map[byte]int{0x02: 2, 0x03: 2, 0x04: 6, 0x06: 62, 0x07: 18, 0x08: 6, 0x09: 18, 0x0A: 14}

// cameraItemHash is the type-1 float property in the P-packet S&0x08 list
// (H-206, H-209, H-234): aim pitch angular velocity (-d(pitch)/dt, deg/s; Pass B r=-0.8113).
const (
	cameraItemHash    = 0xA5B2F3A5
	pPacketS8BoolHash = 0x197AF380 // type 0: 1-byte boolean {0, 1}
	pPacketS8EnumHash = 0x93166CD7 // type 2: 4-byte integer {0, 1, 2}
)

// playerBlockHash is the 717-byte player block of P packets in Y11S1 (H-206, H-207).
// playerBlockHashY11S4 is the 722-byte Y11S4 schema of the same block (H-237).
// playerBlockHashY11S3 is the 718-byte Y11S3 schema (H-401).
const (
	playerBlockHash      = 0x42D554AB
	playerBlockHashY11S3 = 0x2405010A
	playerBlockHashY11S4 = 0x1DA01F18
)

// knownPBlockHashes lists all 14 Y11S4 P-block schema hashes plus historical
// Y9S4-Y11S3 player/weapon hashes that satisfy the two-sub-block invariant
// n1 + n2 + 8 == len_after_hash && n2 % 8 == 0 (H-238, H-501 Pass B validated).
var knownPBlockHashes = map[uint32]bool{
	0x1DA01F18: true, // Y11S4 player (N=187)
	0x2405010A: true, // Y11S3 player (N=184)
	0x93FD52AC: true, // Y11S2 player (N=182)
	0x42D554AB: true, // Y10S4-Y11S1 player (N=179)
	0x33F3D4A0: true, // Y10S2-Y10S4 player (N=178)
	0xDB309A6C: true, // Y9S4-Y10S1 player (N=172)
	0x3D215B63: true, // Y11S3-Y11S4 weapon/gadget (N=14)
	0xAA075363: true, // Y11S1 weapon / Y11S4 44 B prop (N=10)
	0xF288B395: true, // N=3
	0xECBB4B55: true, // N=1
	0x1BBEADBD: true, // N=7
	0x0D968558: true, // N=16
	0x190A55AD: true, // N=2
	0x758D6336: true, // N=4
	0xBAF465AE: true, // N=6
	0x2F505E6F: true, // N=11
	0x8E2318E6: true, // N=5
	0xC2A8FA9D: true, // N=8
}

// playerBlockFields: words of the player block (offsets after the block hash).
// +0x004 goes 0 -> 1 at the death (PlayerLifeState -> 4, 172/172, pass 2);
// the other meanings are probable (H-207, H-221 words, H-223..H-226; H-116
// state-name hashes whose "round state" meaning is wrong).
var playerBlockFields = []struct {
	Off   int
	Name  string
	Level level
}{
	{0x004, "death marker (0 -> 1 at PlayerLifeState -> 4)", levelDecoded},
	{0x030, "target speed", levelProbable},
	{0x034, "movement direction (deg)", levelProbable},
	{0x140, "horizontal speed (m/s)", levelProbable},
	{0x144, "movement direction copy", levelProbable},
	{0x064, "-> 6 at the death", levelProbable},
	{0x0AC, "0 -> 2 at the death", levelProbable},
	{0x0B4, "-> 5 at the death", levelProbable},
	{0x254, "f32 1.0 -> 0.0 at the death", levelProbable},
	{0x03C, "last hit zone ({1, 17} = head)", levelProbable},
	{0x128, "5 = headshot", levelProbable},
	{0x02C, "last hit (damage type?)", levelProbable},
	{0x038, "last hit (hit side)", levelProbable},
	{0x1F8, "last hit (damage type?)", levelProbable},
	{0x150, "ADS state {1, 2}", levelProbable},
	{0x10C, "ADS (f32 1.0)", levelProbable},
	{0x154, "ADS flag", levelProbable},
	{0x0B0, "lean angle {-90, 0, 90}", levelProbable},
	{0x0FC, "leaning flag", levelProbable},
	{0x198, "yaw angular speed (opposite sign)", levelProbable},
	{0x0BC, "shield bearer flag", levelProbable},
	{0x050, "operator ability word", levelProbable},
	{0x088, "operator ability word", levelProbable},
	{0x298, "operator ability word", levelProbable},
	{0x29C, "operator ability word", levelProbable},
	{0x0A4, "attacker-only word", levelProbable},
	{0x0A8, "attacker-only word", levelProbable},
	{0x220, "attacker-only word", levelProbable},
	{0x230, "attacker-only word", levelProbable},
	{0x078, "object in hand", levelProbable},
	{0x08C, "state-name hash (Undefined)", levelProbable},
	{0x098, "state-name hash (Undefined/Started/Finished cycle)", levelProbable},
	{0x0CC, "state-name hash (Intro/Outro)", levelProbable},
	// Pass 4 (H-401, probable): posture, ground aim pitch & ADS blend in 0x42D554AB.
	{0x01C, "stance u32 (0=stand, 1=crouch, 2=prone)", levelProbable},
	{0x0D4, "ground aim pitch deg (valid when +0x064 loco == 0)", levelProbable},
	{0x0E8, "stance f32 (blended stance)", levelProbable},
	{0x1D8, "ADS blend (0..1)", levelProbable},
}

// playerBlockFieldsY11S4: verified aligned words of the 722-byte Y11S4 player
// block 0x1DA01F18 (H-237, H-238, H-447, H-501). Pass B promoted fields with >= 99 %
// or r >= 0.99 independent validation to levelDecoded; stained 1-byte slots are
// omitted so uninitialized padding bytes remain strictly levelFramed.
// Sub-block 1 = [u32 0x02BA][698 B], sub-block 2 = [u32 0x10][16 B all-zero].
var playerBlockFieldsY11S4 = []struct {
	Off   int
	Width int
	Name  string
	Level level
}{
	{0x000, 4, "sub-block 1 length header (0x02BA = 698 B)", levelDecoded},
	{0x004, 4, "death marker (100% == (Loco==6), 344/344 kills)", levelDecoded},
	{0x010, 4, "operator ability word (Skopos shell swap)", levelProbable}, // PR #6
	{0x01C, 4, "stance u32 (0=stand, 1=crouch, 2=prone)", levelDecoded},
	{0x020, 4, "posture / death state word", levelProbable},
	{0x024, 4, "stance / rappel transition state (78% triggered on stance change)", levelProbable}, // PR #6
	{0x028, 4, "hit reaction / flinch state (80% triggered on damage hit)", levelProbable},         // PR #6
	{0x02C, 4, "last hit damage type", levelProbable},
	{0x030, 4, "target speed", levelProbable},
	{0x034, 4, "movement direction deg (sin r=-0.924)", levelProbable},
	{0x038, 4, "last hit side (1=front, 2=back, 3=left, 4=right)", levelProbable},
	{0x03C, 4, "last hit zone ({1, 17} = head, 341/344)", levelDecoded},
	{0x040, 4, "gadget id picked up or retrieved (Y11S3 +96 pickup, PR #18)", levelProbable}, // PR #6
	{0x044, 4, "action id (0x0CF = wall reinforce)", levelProbable},
	{0x048, 4, "item category: 1 throw, 7 drone, 8 deploy, 11 ability (Y11S3 +64, PR #18)", levelProbable},              // PR #6
	{0x04C, 4, "equipped weapon/gadget grip state A (91% on +0x070 swap, lockstep +0x07C)", levelProbable},              // PR #6
	{0x054, 4, "item phase: 1 take out, 2 hold, 3 release, 12 placing, 13 put away (Y11S3 +68, PR #18)", levelProbable}, // PR #6
	{0x060, 4, "locomotion state (0=ground, 5=obs, 6=dead, 7=dbno, 12=rappel)", levelDecoded},
	{0x064, 4, "phone / observation-tool state (r=+0.798 vs Loco==5)", levelProbable}, // PR #6
	{0x068, 4, "weapon ready blend (1.0 -> 0.0 on death/reload)", levelProbable},
	{0x06C, 4, "shield equipped flag", levelProbable},
	{0x070, 4, "weapon action enum (2=reload, 3=fire)", levelProbable},
	{0x074, 4, "equipment blend 0..1", levelProbable},
	{0x07C, 4, "equipped weapon/gadget grip state B (80% on +0x070 swap)", levelProbable},               // PR #6
	{0x080, 4, "vault state / type (r=+0.915 vs Loco==4)", levelProbable},                               // PR #6
	{0x084, 4, "operator ability word (Doc Stim Pistol state {1..7}, 273/273 Doc-only)", levelProbable}, // PR #6
	{0x088, 4, "rappel latched wall param A (zero before rappel)", levelProbable},                       // PR #6
	{0x08C, 4, "0 -> 2 at death", levelProbable},
	{0x090, 4, "rappel latched wall param B (zero before rappel)", levelProbable}, // PR #6
	{0x094, 4, "lean target angle {-90, 0, +90}", levelDecoded},
	{0x098, 4, "gait (0..5)", levelProbable},
	{0x09C, 4, "shield bearer flag B (Blackbeard/Blitz)", levelProbable},                  // PR #6
	{0x0A0, 4, "ladder climb latched state A", levelProbable},                             // PR #6
	{0x0A4, 4, "operator ability word (Ash)", levelProbable},                              // PR #6
	{0x0A8, 4, "DBNO / bleedout state A (r=+0.455 vs DBNO)", levelProbable},               // PR #6
	{0x0B0, 4, "locomotion / rappel graph sub-state (r=-0.874 vs rappel)", levelProbable}, // PR #6
	{0x0B4, 4, "movement gait phase (r=-0.686 vs idle)", levelProbable},                   // PR #6
	{0x0B8, 4, "state-name CRC (Undefined/Started)", levelProbable},
	{0x0BC, 4, "state-name CRC (Undefined/Started/Finished)", levelProbable},
	{0x0C4, 4, "DBNO / bleedout state B (r=+0.455 vs DBNO)", levelProbable},                               // PR #6
	{0x0C8, 4, "timed gadget fuse/arming f32 (0.5/0.6/2.8s: Ash/Solid Snake/Thorn/Wamai)", levelProbable}, // PR #6
	{0x0D4, 4, "state-name CRC (Intro/Cancel/Perform/Outro)", levelProbable},
	{0x0D8, 4, "reinforcing action duration f32 (4.5s wall / 2.9..3.5s hatch)", levelProbable}, // PR #6
	{0x0E4, 4, "ground aim pitch deg (r=0.999907 vs D bit 1)", levelDecoded},
	{0x0E8, 4, "timed gadget state (=3: Ash/Solid Snake/Thorn/Wamai)", levelProbable}, // PR #6
	{0x0F0, 4, "operator ability word (Lion)", levelProbable},                         // PR #6
	{0x0F4, 4, "rappel blend/timing f32 (r=+0.391 vs rappel)", levelProbable},         // PR #6
	{0x100, 4, "aim-body yaw difference deg", levelProbable},
	{0x104, 4, "stance blend (1 - u32(+01C), 99.998%)", levelDecoded},
	{0x108, 4, "leaning flag (100% == (+094 != 0))", levelDecoded},
	{0x10C, 4, "operator ability word (Blitz flash trigger)", levelProbable}, // PR #6
	{0x114, 4, "ADS transition duration s", levelProbable},
	{0x118, 4, "ADS f32 mirror (r=0.9926 vs HUD IsAiming)", levelDecoded},
	{0x120, 4, "melee / strike action state ({5, 6, 7}, lockstep +0x200/+0x204, ads=0/92)", levelProbable}, // PR #6
	{0x124, 4, "shield pitch/angle (Blackbeard/Blitz)", levelProbable},                                     // PR #6
	{0x128, 4, "launcher / ability angle (Doc/Hibana/Solid Snake)", levelProbable},                         // PR #6
	{0x134, 4, "posture / death state word", levelProbable},
	{0x140, 4, "ladder climb latched state B", levelProbable}, // PR #6
	{0x144, 4, "ladder climb latched height", levelProbable},  // PR #6
	{0x148, 4, "horizontal speed m/s (r=0.861 vs transform)", levelProbable},
	{0x14C, 4, "movement direction copy (cos r=0.957)", levelProbable},
	{0x150, 4, "toggled underbarrel/breach/shield ability progress (Buck/Maverick/Blackbeard)", levelProbable}, // PR #6
	{0x154, 4, "toggled underbarrel/breach/shield ability flag (100% lockstep +0x150)", levelProbable},         // PR #6
	{0x158, 4, "ADS state {1=ADS, 2=hip}", levelDecoded},
	{0x15C, 4, "ADS flag {0, 1} (r=0.9926 vs HUD IsAiming)", levelDecoded},
	{0x16C, 4, "action / interaction progress clock (0..1 at +1.0/s)", levelProbable},          // PR #6
	{0x170, 4, "operator ability word (Kapkan EDD)", levelProbable},                            // PR #6
	{0x174, 4, "interaction progress state (100% lockstep with +0x16C/+0x180)", levelProbable}, // PR #6
	{0x178, 4, "direction-name CRC (0/Front/Back)", levelProbable},
	{0x17C, 4, "interaction progress duration (100% lockstep with +0x16C/+0x180)", levelProbable}, // PR #6
	{0x180, 4, "action progress damping decay (100% lockstep with +0x16C)", levelProbable},        // PR #6
	{0x188, 4, "ground slope / elevation angle", levelProbable},
	{0x18C, 4, "latched movement/landing flag (99.6% lockstep with +0x190 ramp)", levelProbable},      // PR #6
	{0x190, 4, "latched movement/landing ramp timer f32 (99.6% lockstep with +0x18C)", levelProbable}, // PR #6
	{0x198, 4, "request-state CRC (NotRequested/Requested)", levelProbable},
	{0x19C, 4, "launcher / underbarrel mode {2, 3} (Ash/Buck/Kaid/Nomad/Solid Snake)", levelProbable}, // PR #6
	{0x1A0, 4, "yaw angular speed opposite sign", levelProbable},
	{0x1A4, 4, "left/right foot stride phase {1, 2} (1=right lifted 65%, 2=left lifted 66%)", levelProbable},               // PR #6
	{0x1AC, 4, "weapon class of the held weapon (fixed per weapon; 4 pistols, 7 shotguns, 8 DMRs, PR #18)", levelProbable}, // PR #6
	{0x1B4, 4, "deploying / interacting flag (r=+0.466 vs reinforcing)", levelProbable},                                    // PR #6
	{0x1C8, 4, "attacker gadget action flag (Gridlock/Nomad/Osa/Thatcher)", levelProbable},                                 // PR #6
	{0x1D0, 4, "ADS blend [0, 1]", levelDecoded},
	{0x1D4, 4, "timed interaction block flag (=1, lockstep +0x1D8/+0x1DC)", levelProbable},                     // PR #6
	{0x1D8, 4, "timed interaction block id ({24, 28}, lockstep +0x1D4/+0x1DC)", levelProbable},                 // PR #6
	{0x1DC, 4, "timed interaction block duration f32 (3.8..9.0s, lockstep +0x1D4/+0x1D8)", levelProbable},      // PR #6
	{0x1E0, 4, "operator-exclusive packed flag (Jager/Thunderbird/Warden, 15,053/15,053)", levelProbable},      // PR #6
	{0x1E4, 4, "rappel mode / inverted state (r=+0.878 vs rappel)", levelProbable},                             // PR #6
	{0x1E8, 4, "prone crawl transition flag (r=+0.448 vs prone)", levelProbable},                               // PR #6
	{0x1F0, 4, "ever-rappelled latched flag A (100% 0 before / 1 after rappel)", levelProbable},                // PR #6
	{0x1FC, 4, "ladder climb entry flag (100% triggered on Loco 0->2)", levelProbable},                         // PR #6
	{0x200, 4, "melee / strike sub-state ({1, 2, 7}, 100% lockstep +0x120/+0x204)", levelProbable},             // PR #6
	{0x204, 4, "melee / strike target id ({3..10} active, latches -1; lockstep +0x120/+0x200)", levelProbable}, // PR #6
	{0x208, 4, "health-associated scalar", levelProbable},
	{0x210, 4, "operator ability word (Lion)", levelProbable},                                                           // PR #6
	{0x218, 4, "attacker-only float param (Ash/Lion/Ram/Solid Snake/Thatcher/Thermite)", levelProbable},                 // PR #6
	{0x224, 4, "rappel duration split f32 (3.830s -> 2.365s + 1.465s; 100% atk, 24/24 trans in rappel)", levelProbable}, // PR #6
	{0x228, 4, "rappel latched param C (zero before rappel)", levelProbable},                                            // PR #6
	{0x22C, 4, "weapon equip sub-state (100% lockstep with +0x018)", levelProbable},                                     // PR #6
	{0x230, 4, "rappel latched param D (zero before rappel)", levelProbable},                                            // PR #6
	{0x234, 4, "ever-rappelled latched flag B (lockstep with +0x1F0)", levelProbable},                                   // PR #6
	{0x238, 4, "airborne vault-over flag (308/308 in loco==4 && gait==5)", levelProbable},                               // PR #6
	{0x24C, 4, "equipped weapon active state duration s (shot/equip/reload)", levelProbable},                            // PR #6
	{0x25C, 4, "f32 1.0 -> 0.0 at death", levelProbable},
	{0x260, 4, "firing / recoil cycle phase ({1, 2} per shot, 3 burst-end; 97.9% with WeaponBlock 4/5)", levelProbable},        // PR #6
	{0x264, 4, "fire mode of the held weapon: 0 automatic, 3 semi-automatic or pump (fixed per class, PR #18)", levelProbable}, // PR #6
	{0x268, 4, "paired 0.833s transition timing A (0.133 / 0.233s, complement +0x26C)", levelProbable},                         // PR #6
	{0x26C, 4, "paired 0.833s transition timing B (0.700 / 0.600s, complement +0x268)", levelProbable},                         // PR #6
	{0x270, 4, "DBNO / prone flag (r=+0.411 vs DBNO)", levelProbable},                                                          // PR #6
	{0x278, 4, "DBNO state C (r=+0.618 vs DBNO)", levelProbable},                                                               // PR #6
	{0x280, 4, "held weapon phase (99.98% bit-exact with Weapon +018)", levelDecoded},
	{0x28C, 4, "reload substate 0..5 (r=0.9983 vs HUD IsReloading)", levelDecoded},
	{0x290, 4, "held weapon +01C mirror", levelProbable},
	{0x2A0, 4, "one-handed gadget stance blend A (Blackbeard/Blitz/IQ/Nomad)", levelProbable}, // PR #6
	{0x2A4, 4, "one-handed gadget stance blend B (Blackbeard/Blitz/IQ/Nomad)", levelProbable}, // PR #6
	{0x2BE, 4, "sub-block 2 length header (0x10 = 16 B)", levelDecoded},
}

// playerBlockFieldsY11S3: words of the 718-byte Y11S3 player block 0x2405010A
// (H-401, retested on 47 rounds from 4 matches; H-420 to H-437, 144 more rounds
// from 10 matches; all recorded by a spectator). A word is decoded only when its
// meaning was checked against another part of the replay, not when it copies
// another word. The one-byte words +88, +520 and +532 are added by gPacket.
// The aim pitch (+220) is added by gPacket when loco (+60) is 0.
var playerBlockFieldsY11S3 = []struct {
	Off   int
	Name  string
	Level level
}{
	{12, "death flag (256 at the death, 335/336)", levelDecoded},
	{24, "stance u32 (0=stand, 1=crouch, 2=prone)", levelProbable},
	{32, "rappel state (2 = was on rappel earlier)", levelProbable},
	{40, "last hit damage type", levelProbable},
	{44, "target speed (r=0.766)", levelProbable},
	{48, "movement direction, body yaw - heading", levelProbable},
	{52, "last hit side (1=front, 2=back, 3=left, 4=right)", levelProbable},
	{56, "last hit zone ({1, 17} = head, 273/275)", levelDecoded},
	{60, "locomotion state (6 = dead, 7 = DBNO, 12 = rappel)", levelProbable},
	{64, "item action category", levelProbable},
	{68, "item action phase", levelProbable},
	{72, "id of the item being handled (12595/12595)", levelDecoded},
	{96, "id of the object being picked up", levelProbable},
	{104, "observation tool phase (2 = in use)", levelProbable},
	{112, "hands state", levelProbable},
	{116, "shield or launcher phase", levelProbable},
	{120, "vault kind", levelProbable},
	{128, "weapon swap phase", levelProbable},
	{132, "lean angle {-90, 0, 90}", levelProbable},
	{140, "gait", levelProbable},
	{176, "rappel phase", levelProbable},
	{180, "6 = falling", levelProbable},
	{196, "duration of the interaction", levelProbable},
	{200, "revive role when loco = 14", levelProbable},
	{220, "ground aim pitch deg", levelProbable},
	{228, "interaction phase", levelProbable},
	{244, "stance f32", levelProbable},
	{248, "yaw angular speed (r=-0.670)", levelProbable},
	{260, "lean flag", levelProbable},
	{272, "ADS transition time", levelProbable},
	{276, "copy of the ADS flag", levelProbable},
	{324, "horizontal speed (r=0.864)", levelProbable},
	{328, "copy of the movement direction", levelProbable},
	{340, "inverse copy of the ADS flag", levelProbable},
	{344, "ADS flag", levelProbable},
	{368, "item action progress", levelProbable},
	{372, "item action duration", levelProbable},
	{392, "slope of the movement", levelProbable},
	{416, "yaw angular speed (r=-0.698)", levelProbable},
	{420, "foot ahead", levelProbable},
	{428, "weapon class", levelProbable},
	{480, "ADS blend 0..1", levelProbable},
	{584, "weapon action duration", levelProbable},
	{604, "shot phase", levelProbable},
	{608, "fire mode", levelProbable},
	{644, "weapon action progress", levelProbable},
	{648, "reload phase (0 = not reloading, 99.92 %)", levelDecoded},
	{668, "operator kit progress", levelProbable},
	{672, "operator kit duration", levelProbable},
}

// weaponBlockHash / weaponBlockHashY11S4: weapon block of P packets (H-228, H-237, H-501).
const (
	weaponBlockHash      = 0xAA075363 // Y11S1 (72 B)
	weaponBlockHashY11S4 = 0x3D215B63 // Y11S3-Y11S4 (88 B)
)

// Entity class hashes (last hash of the SPAWN class chain).
const (
	classPlayerHash = 0x8FC28A7A // players (SPAWN 494 Y11S1-Y11S2 / 478 Y11S3-Y11S4)
	classWeaponHash = 0xF8017953 // weapons (SPAWN 266/262 Y11S1-Y11S3 / 250/234 Y11S4)
	classDroneHash  = 0x16F69084 // drones (SPAWN 154)
	classHeldHash   = 0x24A9CE56 // held weapon/prop carrier (SPAWN 98, carries lists L)
)

// P-packet S&0x02 verified IEEE CRC-32 tag category and value hashes (H-502, H-509).
var p2CategoryHashes = map[uint32]string{
	0x0378E606: "Scopes",
	0x039758B9: "Operators",
	0x21136A7D: "Shotgun",
	0x2784309D: "LightMachineGun",
	0x2DE0BCE2: "Context",
	0x3A367521: "SniperRifle",
	0x4192B22B: "SubMachineGun",
	0x49460560: "WeaponVariant",
	0x4CB9B20C: "Faction",
	0x637AE400: "WeaponAddons",
	0x65977600: "AssaultRifle",
	0x82EA5743: "Launcher",
	0x8C97120A: "WeaponType",
	0x92992653: "Optics",
	0x94C8A274: "Grip",
	0xA57D298D: "Pistol",
	0xB5B44D97: "MachinePistol",
	0xD968C3FE: "Gadgets",
}

var p2ValueHashes = map[uint32]string{
	0x67430BD6: "Attacker", 0xACA20878: "Defender",
	0x7AC5CE80: "Ironsight", 0xC16E7AD7: "Scope",
	0x26296DD2: "Normal", 0x490D11E5: "Angled_Grip", 0x62482AC0: "Stubby_Grip",
	0x560908B1: "Reflex_GEN_A", 0xBAEE77FF: "Reflex_RUS_A", 0xEACC4C8F: "ACOG_Generic_A",
	0x21136A7D: "Shotgun", 0x2784309D: "LightMachineGun", 0x3A367521: "SniperRifle",
	0x4192B22B: "SubMachineGun", 0x65977600: "AssaultRifle", 0x82EA5743: "Launcher",
	0xA57D298D: "Pistol", 0xB5B44D97: "MachinePistol",
	0x16A35533: "UnderbarrelShotgun", 0x5BC27A12: "BallisticShield", 0xC3CDDF1B: "RepulsionLauncher",
	0xB4C6D986: "Masterpiece", 0xBF0F7C63: "Legendary",
	// Verified Operators P2 values
	0x00A82632: "NSY_Clash", 0x01AB9ACC: "Thorn", 0x0A1BAB1D: "Azami", 0x0E456768: "SASR_Mozzie",
	0x1EBE81C3: "GIGN_DOC", 0x216174BC: "SAS_Mute", 0x2FE2BA8A: "Brava", 0x38DDC396: "Striker",
	0x3AC21704: "NavySeals_Valkyrie", 0x456A1B77: "Noor", 0x48D27544: "SecretService_Warden",
	0x49C5B4E0: "GIGN_Montagne", 0x5991A6F0: "Deimos", 0x5C8944AE: "SASR_Gridlock", 0x5F64644D: "JTF2_Buck",
	0x61A06990: "GIGN_Twitch", 0x6C00C0AB: "Rauora", 0x6E0EFCA5: "JTF2_Frost", 0x73E2B771: "UNIT_Maverick",
	0x746656D5: "Spetsnaz_Fuze", 0x75A7EE12: "GIGR_Nomad", 0x84921034: "Sens", 0x87EFA0F2: "Tubarao",
	0xA2894C90: "GSG9_Bandit", 0xA527950A: "SDU_Lesion", 0xA5AF5A49: "Spetsnaz_Kapkan", 0xAB1D2101: "GSG9_IQ",
	0xB3DAE4A8: "SWAT_Thermite", 0xB7271399: "SAS_Thatcher", 0xBA206814: "Osa", 0xBA9FEDF8: "GROM_Ela",
	0xBFA94C1F: "Fenrir", 0xC29795A4: "CIV_Flores", 0xC9E7454D: "Skopos", 0xCA023E71: "FES_Goyo",
	0xD6DBB197: "Sentry", 0xD80E0FA6: "GSG9_Blitz", 0xDF9C64CF: "Ram", 0xE57168CE: "NavySeals_Blackbeard",
	0xE61145B4: "707_Dokkaebi", 0xE62A677F: "Solis", 0xE9A1D305: "SAS_Smoke", 0xEB611233: "GIGR_Kaid",
	0xEF77BC63: "SWAT_Castle", 0xF42377EB: "SWAT_Ash", 0xF4EEC36D: "SAS_Sledge", 0xF55669EC: "707_Vigil",
	0xF7CECEAD: "Grim", 0xFB136F20: "Spetsnaz_Glaz", 0xFE4658BB: "PSC_Aruni",
	// Verified Weapon & Gadget P2 values
	0x0081AD6B: "FNP9", 0x0192AF17: "XK23", 0x0F7AE7BE: "CZ75", 0x159FE9F1: "PR15",
	0x27D3F112: "SIG556", 0x2A38E029: "DesertEagle", 0x2D8E17CD: "EVO3", 0x34D4E92C: "MP7A1",
	0x37B9D0E6: "ReaperMK2", 0x38C98972: "Mac11", 0x39FA066F: "HK_21", 0x3D119652: "UZK50GI",
	0x4890C9C9: "HK33", 0x4A1E76F6: "PechenegPKP", 0x4CDF579B: "JS9", 0x4FBAD0CC: "UDP9",
	0x52A4F2E9: "Dragunov_SVU", 0x53245B76: "Glaive12", 0x563AFE97: "VityazSN", 0x60EA3486: "M14",
	0x63E7FDA2: "870", 0x659FB05C: "GSH18", 0x67B92BE2: "MP5K", 0x68A97AC8: "POF9",
	0x6A9AF055: "M45", 0x6DAB9AA4: "L85A2", 0x6E4C0E8E: "USP45", 0x70A9D457: "AK12",
	0x714A8A22: "TP9", 0x7373FCC7: "HK_G36C", 0x7FD33D39: "P229", 0x80FDC12B: "PCX_33",
	0x87637DB3: "STF12", 0x892F4EE2: "PM9", 0x9452521B: "M590A1_Masterpiece", 0xADE86D7C: "44Automag",
	0xAF2FDF8F: "MBZ19", 0xB306B0FF: "HK_417", 0xB97BB5FA: "SIG1911", 0xBA7F3E13: "FamasG2",
	0xBBA04AB4: "P90", 0xBE88CED6: "STF12Short", 0xBF4B6442: "SDASS", 0xBF9F5C6E: "Sig_MPX",
	0xC4018069: "HK_416", 0xC486C011: "R4C", 0xC751CEAF: "PMR90A2", 0xC9885C5E: "BOSG122",
	0xCAE1C2F2: "Beretta92", 0xCB22D7CF: "44Vendetta", 0xCE998E4A: "STEYR_AUG", 0xD146360C: "57USG",
	0xD3E46CCE: "M4A1", 0xD66C98E7: "MP5MLI", 0xDDC19004: "BERYL762", 0xDE8A2E22: "UMP45",
	0xE7DCF42D: "ARX200", 0xEF6C20A8: "P226", 0xF14D2CB3: "CSRX300", 0xF1F923EC: "CZP10",
	0xF71496CF: "SG552", 0xF9D9CE7E: "PARAFAL",
	0x0753E587: "DroneWall", 0x0EEA68C0: "BlowTorch", 0x135A4FD7: "Claymore", 0x1B1C7365: "CaltropMine",
	0x1DD6A7E1: "ClusterCharge", 0x1F741232: "ConcussionMine", 0x2290D2F8: "ReinforceWall", 0x2F4A3E60: "Drone",
	0x2FFDFBC5: "Thermite", 0x30A33805: "NitroCell", 0x321D1E6B: "StunGrenade", 0x3653AAC2: "ImpactGrenade",
	0x3784B1B3: "SledgeHammer", 0x3A33FF76: "ProximityAlarm", 0x3B1F3D37: "SecondaryHardBreacher",
	0x4729A864: "Kiba", 0x4AE8DBDB: "WaterBreacher", 0x4E4962C2: "CCEShieldMK2", 0x5C0A4085: "Spec_IO",
	0x5F7C6043: "BlackMirror", 0x63888FAE: "Talon8", 0x68285565: "Singularity", 0x71566474: "RazorbloomShell",
	0x77B7B259: "HackerTablet", 0x7C452308: "DeployableShield", 0x8A58D2DA: "Radar", 0x8CC49AA5: "Kludge",
	0x912608FF: "EMPImpact", 0x9342833F: "BulletproofCamera", 0x9F467204: "Fnatt", 0xA85719FA: "BearTrap",
	0xBDC62815: "FragGrenadeV2", 0xC9E7AB0A: "VolcanCanister", 0xCD2403B4: "Slicer", 0xD03F7ADF: "FreezingGrenade",
	0xD06E5F65: "StickyCam", 0xD93D5782: "HorusLanceLauncher", 0xE0CA7F3E: "Crossbow", 0xE8C2195E: "Bonfire",
	0xEDC9664F: "Kawan", 0xEE45EE80: "ElectricGrenade", 0xEEA367ED: "Catcher", 0xF5907EA4: "SmokeGrenade",
	0xFB0A94FA: "KonaStation",
}

// p2CategoryConfirmed and p2ValueConfirmed gate levelDecoded on P-packet S&0x02
// tags strictly to net-new Pass 5 tags observed in >= 20 rounds / >= 3 matches
// (pre-existing Pass 1/2 probable names Operators/Grip/Drone stay levelProbable).
var p2CategoryConfirmed = map[uint32]bool{
	0x0378E606: true, // Scopes (49r/7m)
	0x21136A7D: true, // Shotgun (23r/7m)
	0x4192B22B: true, // SubMachineGun (27r/7m)
	0x4CB9B20C: true, // Faction (49r/7m)
	0x637AE400: true, // WeaponAddons (33r/7m)
	0x65977600: true, // AssaultRifle (21r/7m)
	0x8C97120A: true, // WeaponType (49r/7m)
	0x92992653: true, // Optics (49r/7m)
	0xA57D298D: true, // Pistol (31r/7m)
	0xB5B44D97: true, // MachinePistol (24r/7m)
	0xD968C3FE: true, // Gadgets (49r/7m)
}

var p2ValueConfirmed = map[uint32]bool{
	0x0081AD6B: true, // FNP9 (24r/7m)
	0x1EBE81C3: true, // GIGN_DOC (26r/7m)
	0x21136A7D: true, // Shotgun (23r/7m)
	0x2290D2F8: true, // ReinforceWall (49r/7m)
	0x26296DD2: true, // Normal (49r/7m)
	0x2D8E17CD: true, // EVO3 (27r/7m)
	0x30A33805: true, // NitroCell (24r/7m)
	0x38C98972: true, // Mac11 (24r/7m)
	0x4192B22B: true, // SubMachineGun (27r/7m)
	0x53245B76: true, // Glaive12 (23r/7m)
	0x560908B1: true, // Reflex_GEN_A (25r/7m)
	0x61A06990: true, // GIGN_Twitch (22r/7m)
	0x62482AC0: true, // Stubby_Grip (49r/7m)
	0x65977600: true, // AssaultRifle (21r/7m)
	0x67430BD6: true, // Attacker (49r/7m)
	0x7AC5CE80: true, // Ironsight (49r/7m)
	0x82EA5743: true, // Launcher (49r/7m as value)
	0x9342833F: true, // BulletproofCamera (24r/7m)
	0xA57D298D: true, // Pistol (31r/7m)
	0xACA20878: true, // Defender (49r/7m)
	0xB5B44D97: true, // MachinePistol (24r/7m)
	0xBA7F3E13: true, // FamasG2 (21r/7m)
	0xBDC62815: true, // FragGrenadeV2 (28r/7m)
	0xBE88CED6: true, // STF12Short (21r/7m)
	0xC16E7AD7: true, // Scope (49r/7m)
	0xD66C98E7: true, // MP5MLI (21r/6m)
	0xEACC4C8F: true, // ACOG_Generic_A (49r/7m)
	0xF71496CF: true, // SG552 (21r/7m)
	0xF7CECEAD: true, // Grim (21r/7m)
}

// SoundChannel List 3 verified Wwise FNV-1 switch groups and enums (H-504, H-509).
var soundSwitchGroups = map[uint32]level{
	0x1C73C779: levelDecoded,  // sw_physic_mat (exact FNV-1 + 43 child enums, 49r/7m)
	0xC856C2C9: levelProbable, // sw_f_nav_weapontype (exact FNV-1 + HUD loadout 91-95.6%)
	0xAB5DF464: levelDecoded,  // sw_w_caliber (exact FNV-1 + 5/5 child enums, 49r/7m)
	0xE23C7634: levelProbable, // sw_physic_matdebris (exact FNV-1 + LORO spatial 76.2%)
	0x5AE9D507: levelProbable, // sw_physic_impact_velocity (exact FNV-1)
	0xD2201939: levelProbable, // hit feedback target type (behavioral, 11x HP-drop enrichment)
}

var soundSwitchEnums = map[uint32]level{
	// sw_w_caliber: light (23r/7m) and med (46r/7m) >= 20r/3m -> Decoded;
	// 12gauge (6r/3m), heavy (18r/7m), noshell (7r/2m) < 20r -> Probable.
	0x98BEBD61: levelDecoded, 0x5ED8670F: levelDecoded,
	0xA4B410A7: levelProbable, 0x4ABC5AE4: levelProbable, 0xC053DCD0: levelProbable,
	// sw_f_nav_weapontype (5/5 exact FNV-1 enums, probable per Pass B <99% HUD match)
	0x80CA888C: levelProbable, 0x60F7A92F: levelProbable, 0xB948BEA7: levelProbable,
	0x4F7B686A: levelProbable, 0x60D2D808: levelProbable,
	// sw_physic_mat: exact FNV-1 enums kept Probable (hardwoodfloor_nb 51,191/51,766 = 98.889% < 99%).
	0x50F01389: levelProbable, // sw_physic_mat_hardwoodfloor_nb (51,191/51,766 = 98.889% panel overlap)
	0x8AE21EF3: levelProbable, // sw_physic_mat_wood_gen_nb (30,642/32,700 = 93.706% panel overlap)
	0x95C53048: levelProbable, // sw_physic_mat_concrete_nb
	0x9D85AEA1: levelProbable, 0x4D2FF233: levelProbable, 0xBF31F2CE: levelProbable,
	0x0E0F4646: levelProbable, 0xBF312EC0: levelProbable, 0xA19D2AA6: levelProbable,
	0x1560533B: levelProbable, 0x16C327D5: levelProbable, 0x1F5C1CFC: levelProbable,
	0xE7593CBE: levelProbable, 0x31E007A8: levelProbable, 0xC54C13BC: levelProbable,
	0x928B69DD: levelProbable, 0x82347AE1: levelProbable, 0x2A8D7F6A: levelProbable,
	0x356C1CDB: levelProbable, 0xBA949505: levelProbable, 0x544DBA3B: levelProbable,
	0x86C0EA49: levelProbable, 0x5F5F1945: levelProbable, 0xC3C85132: levelProbable,
	0x0293630E: levelProbable, 0x293FCF16: levelProbable, 0xD9EE66DE: levelProbable,
	0x2BA153ED: levelProbable, 0xC611981B: levelProbable, 0x5FDEE2FE: levelProbable,
	0xAF3A1798: levelProbable, 0x6504BDCC: levelProbable, 0xAD720C10: levelProbable,
	0x7E8840D9: levelProbable, 0x0D0C0C7F: levelProbable, 0x547F6C66: levelProbable,
	0x10770712: levelProbable, 0xAC774877: levelProbable, 0xD9FD4E39: levelProbable,
	0xDC56AF71: levelProbable, 0x7447783C: levelProbable, 0xF0323801: levelProbable,
	0x2F796D8B: levelProbable, 0xE1A25145: levelProbable, 0xAB34A9F1: levelProbable,
	// sw_physic_matdebris (6/7 enums)
	0x6E948338: levelProbable, 0xA5EE7034: levelProbable, 0xB478AF0F: levelProbable,
	0xBD8F5ECD: levelProbable, 0xBFB2DC40: levelProbable, 0xF3AFA43B: levelProbable,
	// sw_physic_impact_velocity (2/2 enums)
	0x3EA956EF: levelProbable, 0xAC7BD0FE: levelProbable,
}

// SoundChannel List 4 float parameter hashes (H-341, H-504, H-509).
const (
	rtpcPawnSpeed  uint32 = 0xA644FE30 // gp_f_characterspeed (also Player D bit 19/20)
	rtpcSpeed2     uint32 = 0x407A86F5 // pawn movement speed m/s (r=0.816 vs P+148)
	rtpcPawnList18 uint32 = 0xDB16A235 // gp_f_mobility / armor rating {0,50,100} (65/65 ops pure)
	rtpcPawnShield uint32 = 0x72803565 // gp_f_shield (125/125 shield-capable ops)
)

var soundRTPCs = map[uint32]level{
	0xDB16A235: levelDecoded,  // gp_f_mobility (operator armor rating, 65/65 ops pure, 100% direct_pawn)
	0x72803565: levelProbable, // gp_f_shield (exact FNV-1 + 125/125 shield ops)
	0x22564766: levelProbable, // gp_s_w_silencer (exact FNV-1 + Wwise bank)
	0xA644FE30: levelProbable, // gp_f_characterspeed (exact FNV-1 + r=0.649)
	0x475BB68B: levelProbable, // gp_s_w_triggerrate (exact FNV-1)
	0x122FA52C: levelProbable, // gp_s_zotocanister (exact FNV-1, 1 round)
	0x407A86F5: levelProbable, // pawn speed m/s (r=0.816)
	0x5784273F: levelProbable, // emitter-listener floor delta (r=0.766)
	0x9AD37751: levelProbable, // propagation distance/floor tier
	0x4D1BA6F7: levelProbable, // unoccluded acoustic state
	0x877A8A9E: levelProbable, // occluded acoustic state
	0x5D454F88: levelProbable, // signed portal indicator
	0xFB13007A: levelProbable, // portal indicator magnitude
	0xF634093A: levelProbable, // auto-fire burst shot count
	0x3A68E666: levelProbable, // quantized drone motor speed (r=0.694)
	// PR #6 (H-441, probable, behavioral; not name-verified):
	0x51E1C244: levelProbable, // spatial acoustic zone (92.9% 2 m voxel pure)
	0x15EBD459: levelProbable, // spatial acoustic zone flag {0, 1} (92.2% 2 m voxel pure)
	0x0FAD1811: levelProbable, // spatial acoustic zone flag {0, 1} (85.8% 2 m voxel pure)
	0xB6D72E81: levelProbable, // spatial acoustic height / clearance (75.5% 2 m voxel pure)
	0x1F68B577: levelProbable, // transient emitter propagation distance (0.07..42.05 m)
}

// FXChannel verified IEEE CRC-32 parameter hashes (H-505, H-509).
var fxParamHashes = map[uint32]level{
	0x31B59556: levelProbable, // world position XYZ
	0x301274B5: levelDecoded,  // FX_COLOR (22r/7m)
	0x66B0F313: levelDecoded,  // FX_TEAMCOLOR (49r/7m)
	0x4AB8E3F1: levelDecoded,  // FX_PARTICLE_COLOR (49r/7m)
	0xB20CBA99: levelDecoded,  // FX_IMPACTDIRECTION (49r/7m, 99.6% BulletRay alignment)
	0x18A9B2C5: levelDecoded,  // FX_RADIUS_RATIO (49r/7m)
	0x300BCC9A: levelDecoded,  // FX_PARTICLE_VELOCITY (49r/7m)
	0x1EA8E1BF: levelProbable, // FX_BULLET_TRACER_DIRECTION (11r/6m < 20r)
	0x5EE5E952: levelDecoded,  // surface normal quaternion (100% specular reflection law)
	0xD096B6C7: levelDecoded,  // reflected ray quaternion (100% specular reflection law)
	// PR #6 (H-441, H-446, probable, behavioral; not name-verified):
	0x586975EF: levelProbable, // list 2 boolean enable flag (100% == 1, lockstep 0x4AE6B21F)
	0x4AE6B21F: levelProbable, // list 2 boolean enable flag (100% == 1, lockstep 0x586975EF)
	0x3E3DC88F: levelProbable, // list 2 discrete mode enum {3, 4, 6}
	0x77EC438C: levelProbable, // FX intensity / colour scalar (H-328)
	0x87174651: levelProbable, // normalized [0, 1] scalar (lockstep 0xD096B6C7)
	0x3B94D8AE: levelProbable, // normalized [0, 1] scalar (lockstep 0xD096B6C7)
	0xF790E0F5: levelProbable, // normalized [0, 1] blend / decay scalar
	0x89ABADD3: levelProbable, // list 7 kind 3 RGBA colour op
	0x60C808E6: levelProbable, // list 7 kind 3 world position op
	0x17CF3870: levelProbable, // list 7 kind 3 world position op
	0x06886AFA: levelProbable, // list 7 kind 3 world position op
}

// listRootOriginHash: Lists L item 0x02325860 = SOCKET_ATT_Gun3rd (H-239, H-502).
const listRootOriginHash uint32 = 0x02325860

// ---- Other sections -------------------------------------------------------

// d354Size: record size per list bit of 0xD354FE63 (H-307). Bit 0 is
// 56 bytes + 2 x ([u8 k <= 1] + k x [u8 kind][38 bytes unless kind 0xFF]).
var d354Size = [8]int{0, 24, 24, 16, 16, 11, 8, 12}

// d3d6aOrder / d3d6aSize: list order and record sizes of 0x3D6AEEF5 (H-311).
// Bit 6 = [u32][u32][u32 k][k x 16]; bit 7 is typed by its first byte.
var (
	d3d6aOrder   = [8]int{0, 2, 3, 4, 5, 1, 6, 7}
	d3d6aSize    = map[int]int{0: 36, 2: 12, 3: 12, 4: 24, 5: 24, 1: 7}
	d3d6aB7Kinds = map[byte]int{1: 34, 2: 6, 3: 41}
)
