// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Код сгенерирован TestXMLEnumGen (ENGINE_XML_ENUM_ZIP, ENGINE_XDTO_MODEL) по модели EDT, модели XDTO
// платформы и корпусам conform/corpus.json; руками не править.
package main

// xmlEnumText – перечисления листовых свойств XML формы и объекта: ключ «вид:тег», за ним – значения.
const xmlEnumText = `
form:AutoCorrectionOnTextInput Auto DontUse Use
form:AutoSaveDataInSettings DontUse Use
form:AutoShowClearButtonMode Always Auto FilledOnly
form:AutoShowOpenButtonMode Always Auto FilledOnly
form:AutoTime CurrentOrFirst CurrentOrLast DontUse First Last
form:Behavior Auto Collapsible PopUp Usual
form:ButtonImportance Main Normal Supplementary
form:CheckBoxType Auto CheckBox Switcher Tumbler
form:ChildItemsWidth Auto Equal LeftNarrow LeftNarrowest LeftWide LeftWidest
form:ChoiceButtonRepresentation Auto ShowInDropList ShowInDropListAndInInputField ShowInInputField
form:ChoiceFoldersAndItems Auto Folders FoldersAndItems Items
form:ChoiceHistoryOnInput Auto DontUse
form:CommandBarLocation Auto Bottom None Top
form:ControlRepresentation Button ButtonInParentElement Picture TitleHyperlink
form:DateFractions Date DateTime Time
form:DrawingSelectionShowMode Auto DontShow Show
form:EditMode Auto Directly Enter EnterOnInput
form:EditTextUpdate Always Auto DontUse OnValueChange
form:EnterKeyBehavior ControlNavigation DefaultButton
form:FileDragMode AsFile AsFileRef
form:FixingInTable Left None Right
form:FooterHorizontalAlign Auto Center Left Right
form:GroupHorizontalAlign Auto Center Left Right
form:GroupVerticalAlign Auto Bottom Center Top
form:HeaderHorizontalAlign Auto Center Left Right
form:HorizontalAlign Auto Center Justify Left Middle Right
form:HorizontalLocation Auto Center Left Right
form:HorizontalSpacing Auto Double Half None OneAndHalf Single
form:IncompleteChoiceMode OnActivate OnEnterPressed
form:InitialListView Auto Beginning End
form:InitialTreeView ExpandAllLevels ExpandTopLevel NoExpand
form:MarkingAppearance BothSides BottomRight DontShow TopLeft
form:Output Auto Disable Enable
form:PagesRepresentation Auto None Swipe TabsOnBottom TabsOnLeftHorizontal TabsOnRightHorizontal TabsOnTop
form:PictureLocation Auto Bottom Center Left Right Top
form:PictureSize AutoSize AutoSizeIgnoreScale ByFontSize Proportionally RealSize RealSizeIgnoreScale Stretch Tile
form:RadioButtonType Auto RadioButtons Tumbler
form:RefreshRequest None PullFromBottom PullFromTop PullFromTopOrBottom
form:ReportFormType Main Settings Variant
form:Representation Auto Bottom Broken BrokenTilt Compact GroupBox HierarchicalList LeftHor LeftLine Line List
	Margin MobileBottom MobileMargin MobileMarginLeftLine MobileSwipe MobileTop MobileVer None NoneBigTitle
	NormalSeparation Picture PictureAndText RightHor Smooth StrongSeparation Swipe TabsOnBottom TabsOnLeftHorizontal
	TabsOnRightHorizontal TabsOnTop Text TextPicture Top Tree Usual WeakSeparation
form:RepresentationInContextMenu AdditionalInContextMenu Auto None OnlyInContextMenu
form:RowInputMode AfterCurrentRow BeforeCurrentRow EndOfList EndOfWindow
form:RowSelectionMode Auto Cell Row
form:SaveDataInSettings DontUse UseList
form:ScalingMode Auto Compact Normal
form:SearchControlLocation Auto CommandBar None
form:SearchOnInput Auto DontUse Use
form:SearchStringLocation Auto Bottom CommandBar FormCaption None PullFromTop Top
form:SelectionMode Interval MultiRow Multiple Single SingleRow
form:SelectionShowMode Always DontShow WhenActive WhenMultipleCellsSelected WhenMultipleCellsSelectedWhenActive
form:Shape Auto Block Document DownArrow Ellipse File Folder HorizontalBrackets LeftArrow LeftRightArrow None Oval
	RightArrow UpArrow UpDownArrow Usual VerticalBrackets
form:ShapeRepresentation Always Auto None WhenActive
form:SpecialTextInputMode Auto Digits DigitsAndPunctuation Email None PhoneNumber URL
form:SpellCheckingOnTextInput Auto DontUse Use
form:ThroughAlign Auto DontUse Use
form:TitleLocation Auto Bottom Left None Right Top
form:ToolTipRepresentation Auto Balloon Button None ShowAuto ShowBottom ShowLeft ShowRight ShowTop
form:UpdateOnDataChange Auto DontUpdate
form:UseForFoldersAndItems Folders FoldersAndItems Items
form:UsePostingMode Ask Auto RealTime Regular
form:ValueChange Clear DontChange
form:VerticalAlign Auto Bottom Center Top
form:VerticalSpacing Auto Double Half None OneAndHalf Single
form:ViewScalingMode Auto Large Normal
form:ViewStatusLocation Auto Bottom None Top
form:WarningOnEditRepresentation Auto DontShow Show
form:drawGridMode Chess Dots Lines None
form:gridLinesShowMode Auto DontShow Show
form:horizontalAlignment Auto Center Left Right
form:itemsTimeRepresentation BeginAndEndTime BeginTime DontDisplay
form:labelOrientation Auto CustomAngle Horizontal Vertical
form:marker AlphaGradientCircle Alternation Auto BigCircle BigSquare BigTriangle Circle Darts ExclamationPoint
	GradientCircle LittleCircle LittleSquare LittleTriangle None Pin QuestionMark Rect Rhomb
form:maxValueDetectionMethod AutoDetect UseValue UseValueWithLimitations
form:minValueDetectionMethod AutoDetect UseValue UseValueWithLimitations
form:scaleLabelLocation Auto Inside None Outside
form:showTitle Auto DontShow Show
form:titlePlacement Auto Bottom Left None PlotArea Right SpecialArea Top WithAxis
form:useOutput Auto Disable Enable
form:verticalAlignment Auto Bottom Center Top
form:xLabelsOrientation Auto CustomAngle Horizontal Vertical
obj:AuthenticationSeparation DontUse Separate
obj:AutoUse DontUse Use
obj:Category ActionsPanel FormCommandBar FormNavigationPanel NavigationPanel
	eHTEVCInternalErrorFunctionNotImplemented
obj:ChoiceDataGetModeOnInputByString Background Directly
obj:ChoiceFoldersAndItems Auto Folders FoldersAndItems Items
obj:ChoiceHistoryOnInput Auto DontUse
obj:ChoiceMode BothWays FromForm QuickChoice
obj:ClientApplicationTheme Auto Dark Light
obj:ClientApplicationWindowsOpenVariant OpenDataInDialogs OpenDataInTabs
obj:CodeAllowedLength Fixed Variable
obj:CodeSeries WholeCatalog WholeCharacteristicKind WholeChartOfAccounts WithinOwnerSubordination
	WithinSubordination
obj:CodeType Number String
obj:ConfigurationExtensionsSeparation DontUse Separate
obj:CreateOnInput Auto DontUse Use
obj:DataHistory DontUse Use
obj:DataLockControlMode Automatic AutomaticAndManaged Managed
obj:DataSeparation DontUse Separate
obj:DatabaseTablespacesUseMode DontUse Use
obj:DateFractions Date DateTime Time
obj:DefaultPresentation AsCode AsDescription AsNumber
obj:DefaultRunMode Auto ManagedApplication OrdinaryApplication
obj:DependenceOnCalculationTypes DontUse OnActionPeriod OnRegistrationPeriod
obj:EditType BothWays InDialog InList
obj:FillChecking DontCheck ShowError
obj:FormType Managed Ordinary
obj:FullTextSearch DontUse Use
obj:FullTextSearchOnInputByString DontUse Use
obj:HTTPMethod Any CONNECT COPY DELETE GET HEAD LOCK MERGE MKCOL MOVE OPTIONS PATCH POST PROPFIND PROPPATCH PUT
	TRACE UNLOCK
obj:HierarchyType HierarchyFoldersAndItems HierarchyOfItems
obj:Indexing DontIndex Index IndexWithAdditionalOrder
obj:InformationRegisterPeriodicity Day Month Nonperiodical Quarter RecorderPosition Second Year
obj:InterfaceCompatibilityMode Taxi TaxiEnableVersion8_2 TaxiEnableVersion8_5 Version8_2 Version8_2EnableTaxi
	Version8_5 Version8_5EnableTaxi
obj:MACommandInterfaceDisplays Bottom None Top
obj:MainClientApplicationWindowInterfaceVariant NavigationLeft NavigationTop
obj:ModalityUseMode DontUse Use UseWithWarnings
obj:MoveBoundaryOnPosting DontMove Move
obj:NumberAllowedLength Fixed Variable
obj:NumberPeriodicity Day Month Nonperiodical Quarter Year
obj:NumberType Number String
obj:ObjectAutonumerationMode AutoFree NotAutoFree
obj:OnMainServerUnavalableBehavior Auto DontChangeBehavior MakeDisable
obj:ParameterUseMode Multiple Single
obj:Periodicity Day Month Quarter Year
obj:Posting Allow Deny
obj:PredefinedDataUpdate Auto AutoUpdate DontAutoUpdate
obj:RealTimePosting Allow Deny
obj:RegisterRecordsDeletion AutoDelete AutoDeleteOff AutoDeleteOnUnpost
obj:RegisterRecordsWritingOnPost WriteModified WriteSelected
obj:RegisterType Balance Turnovers
obj:Representation Auto Bottom Broken BrokenTilt Compact GroupBox HierarchicalList LeftHor LeftLine Line List Margin
	MobileBottom MobileMargin MobileMarginLeftLine MobileSwipe MobileTop MobileVer None NoneBigTitle NormalSeparation
	Picture PictureAndText RightHor Smooth StrongSeparation Swipe TabsOnBottom TabsOnLeftHorizontal
	TabsOnRightHorizontal TabsOnTop Text TextPicture Top Tree Usual WeakSeparation
obj:ReturnValuesReuse DontUse DuringRequest DuringSession
obj:ReuseSessions AutoUse DontUse Use
obj:ScriptVariant English Russian
obj:SearchStringModeOnInputByString AnyPart Begin
obj:SeparatedDataUse Independently IndependentlyAndSimultaneously
obj:SequenceFilling AutoFill AutoFillOff
obj:SubordinationUse ToFolders ToFoldersAndItems ToItems
obj:SynchronousPlatformExtensionAndAddInCallUseMode DontUse Use UseWithWarnings
obj:TaskNumberAutoPrefix BusinessProcessNumber DontUse
obj:TemplateType ActiveDocument AddIn BinaryData DataCompositionAppearanceTemplate DataCompositionSchema
	GeographicalSchema GraphicalSchema HTMLDocument SpreadsheetDocument TextDocument
obj:TransferDirection In InOut Out
obj:TypeReductionMode DeleteData Deny TransformValues
obj:UseInInterfaceCompatibilityMode Any Taxi Version85
obj:UsersSeparation DontUse Separate
obj:ValueChange Clear DontChange
obj:Version85InterfaceMigrationMode DontUse Use
obj:WorkingAreaTemplate OneColumn TwoColumnsEqualWidth TwoColumnsVariableWidth
obj:WriteMode Independent RecorderSubordinate
obj:functionality Ads AllFilesAccess AllIncomingShareRequestsTypesProcessing ApplicationUsageStatistics
	AudioPlaybackAndVibration AutoSendSMS BackgroundAudioPlaybackAndVibration BackgroundAudioRecording
	BackgroundLocation BarcodeScanning Biometrics BluetoothPrinters Calendars CallLog CallProcessing Camera Contacts
	DocumentScanning Geofences InAppPurchases IncomingShareRequests InstallPackages LocalNotifications Location
	Microphone MusicLibrary NFC NumberDialing OSBackup PersonalComputerFileExchange PictureAndVideoLibraries
	PushNotifications ReceiveSMS SMSLog SpeechToText TextToSpeech Videoconferences WiFiPrinters
`
