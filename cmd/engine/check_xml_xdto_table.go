// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Код сгенерирован TestXDTOGen (ENGINE_XDTO_MODEL) по модели XDTO платформы 8.3.27; руками не править.
package main

// xmlXDTOText – типы XDTO содержимого макетов (разбор – xdtoLoad).
const xmlXDTOText = `
n http://v8.1c.ru/8.1/data-composition-system/appearance-template
n http://v8.1c.ru/8.1/data-composition-system/area-template
n http://v8.1c.ru/8.1/data-composition-system/common
n http://v8.1c.ru/8.1/data-composition-system/core
n http://v8.1c.ru/8.1/data-composition-system/details
n http://v8.1c.ru/8.1/data-composition-system/schema
n http://v8.1c.ru/8.1/data-composition-system/settings
n http://v8.1c.ru/8.1/data/core
n http://v8.1c.ru/8.1/data/ui
n http://v8.1c.ru/8.1/xdto
n http://v8.1c.ru/8.2/data/spreadsheet
n http://v8.1c.ru/8.2/managed-application/dynamic-list-data
n http://v8.1c.ru/8.2/managed-application/dynamic-list-server
n http://v8.1c.ru/8.3/xcf/readable
n http://www.w3.org/2001/XMLSchema
o 0:AppearanceTemplate 3:ParameterValues 0
	3:item 3:ParameterValue
o 0:AppearanceTemplateAppearance 3:ParameterValues 0
	3:item 3:ParameterValue
o 1:AreaTemplateParameter - 0
	1:name 14:string
o 1:ChartAppearance 3:ParameterValues 0
	3:item 3:ParameterValue
o 1:ChartGroupAppearance 3:ParameterValues 0
	3:item 3:ParameterValue
o 1:ChartResourceAppearance 3:ParameterValues 0
	3:item 3:ParameterValue
o 1:DetailsAreaTemplateParameter 1:AreaTemplateParameter 0
	1:name 14:string 1:fieldExpression 1:DetailsAreaTemplateParameterFieldExpression
	1:mainAction 4:DataCompositionDetailsProcessingAction
o 1:DetailsAreaTemplateParameterFieldExpression - 0
	1:field 14:string 1:expression 14:string
o 1:ExpressionAreaTemplateParameter 1:AreaTemplateParameter 0
	1:name 14:string 1:expression 14:string
o 1:FieldAppearance 3:ParameterValues 0
	3:item 3:ParameterValue
o 1:TableCellAppearance 3:ParameterValues 0
	3:item 3:ParameterValue
v 2:DataCompositionAccountingBalanceType e None Debit Credit
v 2:DataCompositionAreaTemplateType e Header Footer HierarchicalHeader HierarchicalFooter OverallHeader
	OverallFooter
v 2:DataCompositionBalanceType e None OpeningBalance ClosingBalance
v 2:DataCompositionPeriodType e Main Specify Additional
o 2:DataSetFieldRole - 0
	2:periodNumber 14:integer 2:periodType 2:DataCompositionPeriodType 2:dimension 14:boolean
	2:parentDimension 14:string 2:account 14:boolean 2:accountTypeExpression 14:string 2:balance 14:boolean
	2:balanceGroupName 14:string 2:balanceType 2:DataCompositionBalanceType
	2:accountingBalanceType 2:DataCompositionAccountingBalanceType 2:accountField 14:string
	2:ignoreNullValues 14:boolean 2:required 14:boolean 2:dimensionAttribute 14:boolean
o 2:OrderExpression - 0
	2:expression 14:string 2:orderType 3:DataCompositionSortDirection 2:autoOrder 14:boolean
o 3:Appearance 3:ParameterValues 0
	3:item 3:ParameterValue
v 3:DataCompositionGroupType e Items Hierarchy HierarchyOnly
v 3:DataCompositionParameterUse e Always Auto
v 3:DataCompositionPeriodAdditionType e None Year HalfYear Quarter Month TenDays Week Day Hour Minute Second
	YearSinceBeginOfPeriod HalfYearSinceBeginOfPeriod QuarterSinceBeginOfPeriod MonthSinceBeginOfPeriod
	WeekSinceBeginOfPeriod DaySinceBeginOfPeriod HourSinceBeginOfPeriod MinuteSinceBeginOfPeriod
	YearSinceBeginOfPeriod445 HalfYearSinceBeginOfPeriod445 QuarterSinceBeginOfPeriod445 MonthSinceBeginOfPeriod445
v 3:DataCompositionSortDirection e Asc Desc
o 3:InputParameters 3:ParameterValues 0
	3:item 3:ParameterValue
o 3:ParameterValue - 0
	3:use 14:boolean 3:parameter 3:Parameter 3:value 14:anyType 3:item 3:ParameterValue
o 3:ParameterValues - 0
	3:item 3:ParameterValue
v 4:DataCompositionDetailsProcessingAction e None DrillDown Filter Order Group OpenValue ApplyAppearance
o 5:AvailableValue - 0
	5:value 14:anyType 5:presentation 14:anyType
o 5:CalculatedField - 0
	5:dataPath 14:string 5:expression 14:string 5:title 14:anyType 5:useRestriction 5:FieldUseRestriction
	5:presentationExpression 14:string 5:orderExpression 2:OrderExpression 5:appearance 3:Appearance
	5:availableValue 5:AvailableValue 5:valueType 7:TypeDescription 5:inputParameters 3:InputParameters
o 5:DataCompositionSchema - 0
	5:dataSource 5:DataSource 5:dataSet 5:DataSet 5:dataSetLink 5:DataSetLink 5:calculatedField 5:CalculatedField
	5:totalField 5:TotalField 5:parameter 5:Parameter 5:nestedSchema 5:NestedDataCompositionSchema
	5:template 5:TemplateDefinition 5:fieldTemplate 5:FieldTemplate 5:groupTemplate 5:GroupTemplate
	5:groupHeaderTemplate 5:GroupTemplate 5:totalFieldsTemplate 5:TotalFieldsTemplate 5:defaultSettings 6:Settings
	5:settingsVariant 6:SettingsVariant
o 5:DataSet - 0
	5:name 14:string 5:field 5:DataSetField
o 5:DataSetField - 0
o 5:DataSetFieldField 5:DataSetField 0
	5:dataPath 14:string 5:field 14:string 5:title 14:anyType 5:useRestriction 5:FieldUseRestriction
	5:attributeUseRestriction 5:FieldUseRestriction 5:role 2:DataSetFieldRole 5:presentationExpression 14:string
	5:orderExpression 2:OrderExpression 5:inHierarchyDataSet 14:string 5:inHierarchyDataSetParameter 14:string
	5:valueType 7:TypeDescription 5:appearance 3:Appearance 5:availableValue 5:AvailableValue
	5:inputParameters 3:InputParameters
o 5:DataSetFieldFolder 5:DataSetField 0
	5:dataPath 14:string 5:title 14:anyType 5:useRestriction 5:FieldUseRestriction
o 5:DataSetFieldNestedDataSet 5:DataSetField 0
	5:dataPath 14:string 5:field 14:string 5:title 14:anyType
o 5:DataSetLink - 0
	5:sourceDataSet 14:string 5:destinationDataSet 14:string 5:sourceExpression 14:string
	5:destinationExpression 14:string 5:parameter 14:string 5:parameterListAllowed 14:boolean
	5:linkConditionExpression 14:string 5:startExpression 14:string 5:required 14:boolean
o 5:DataSetObject 5:DataSet 0
	5:name 14:string 5:field 5:DataSetField 5:dataSource 14:string 5:objectName 14:string
o 5:DataSetQuery 5:DataSet 0
	5:name 14:string 5:field 5:DataSetField 5:dataSource 14:string 5:query 14:string 5:autoFillFields 14:boolean
	5:useQueryGroupIfPossible 14:boolean
o 5:DataSetUnion 5:DataSet 0
	5:name 14:string 5:field 5:DataSetField 5:item 5:DataSet
o 5:DataSource - 0
	5:name 14:string 5:dataSourceType 14:string 5:connectionString 14:string
o 5:FieldTemplate - 0
	5:field 3:Field 5:template 14:string
o 5:FieldUseRestriction - 0
	5:field 14:boolean 5:condition 14:boolean 5:group 14:boolean 5:order 14:boolean
o 5:GroupTemplate - 0
	5:groupField 3:Field 5:groupName 14:string 5:templateType 2:DataCompositionAreaTemplateType 5:template 14:string
o 5:NestedDataCompositionSchema - 0
	5:name 14:string 5:title 14:anyType 5:URL 14:string 5:schema 5:DataCompositionSchema 5:settings 6:Settings
o 5:Parameter - 0
	5:name 14:string 5:title 14:anyType 5:valueType 7:TypeDescription 5:value 14:anyType 5:useRestriction 14:boolean
	5:expression 14:string 5:availableValue 5:AvailableValue 5:valueListAllowed 14:boolean
	5:availableAsField 14:boolean 5:functionalOptionsParameter 14:string 5:inputParameters 3:InputParameters
	5:denyIncompleteValues 14:boolean 5:use 3:DataCompositionParameterUse
o 5:TemplateDefinition - 0
	5:name 14:string 5:template 14:anyType 5:parameter 1:AreaTemplateParameter
o 5:TotalField - 0
	5:dataPath 14:string 5:expression 14:string 5:group 14:string
o 5:TotalFieldsTemplate - 0
	5:groupField1 3:Field 5:groupName1 14:string 5:templateType1 2:DataCompositionAreaTemplateType
	5:groupField2 3:Field 5:groupName2 14:string 5:templateType2 2:DataCompositionAreaTemplateType 5:template 14:string
o 6:AppearanceField - 0
	6:use 14:boolean 6:field 3:Field
o 6:AppearanceFields - 0
	6:item 6:AppearanceField
o 6:Case - 0
	6:item 6:CaseItem
o 6:CaseItem - 0
	6:use 14:boolean 6:filter 6:Filter 6:value 14:anyType 6:presentationValue 14:string
	6:lwsPresentationValue 7:LocalStringType
o 6:ChartGroup - 0
	6:use 14:boolean 6:name 14:string 6:groupItems 6:GroupItems 6:filter 6:Filter 6:order 6:Order
	6:selection 6:Selection 6:conditionalAppearance 6:ConditionalAppearance
	6:outputParameters 6:ChartGroupOutputParameterValues 6:item 6:ChartGroup 6:id 14:string
	6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string 6:userSettingPresentation 14:anyType
	6:itemsViewMode 6:DataCompositionSettingsItemViewMode 6:itemsUserSettingID 14:string
	6:itemsUserSettingPresentation 14:anyType 6:groupState 6:DataCompositionSettingsItemState
o 6:ChartGroupOutputParameterValues 3:ParameterValues 0
	3:item 3:ParameterValue
o 6:ChartOutputParameterValues 3:ParameterValues 0
	3:item 3:ParameterValue
o 6:CompositionOutputParameterValues 3:ParameterValues 0
	3:item 3:ParameterValue
o 6:ConditionalAppearance - 0
	6:item 6:ConditionalAppearanceItem 6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string
	6:userSettingPresentation 14:anyType
o 6:ConditionalAppearanceItem - 0
	6:use 14:boolean 6:selection 6:AppearanceFields 6:filter 6:Filter 6:appearance 3:Appearance
	6:presentation 14:anyType 6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string
	6:userSettingPresentation 14:anyType 6:useInGroup 6:DataCompositionConditionalAppearanceUse
	6:useInHierarchicalGroup 6:DataCompositionConditionalAppearanceUse
	6:useInOverall 6:DataCompositionConditionalAppearanceUse
	6:useInFieldsHeader 6:DataCompositionConditionalAppearanceUse
	6:useInHeader 6:DataCompositionConditionalAppearanceUse 6:useInParameters 6:DataCompositionConditionalAppearanceUse
	6:useInFilter 6:DataCompositionConditionalAppearanceUse
	6:useInResourceFieldsHeader 6:DataCompositionConditionalAppearanceUse
	6:useInOverallHeader 6:DataCompositionConditionalAppearanceUse
	6:useInOverallResourceFieldsHeader 6:DataCompositionConditionalAppearanceUse
v 6:DataCompositionComparisonType e Equal NotEqual Less LessOrEqual Greater GreaterOrEqual Contains InList
	InListByHierarchy InHierarchy NotContains NotInList NotInListByHierarchy NotInHierarchy Filled NotFilled BeginsWith
	NotBeginsWith Like NotLike
v 6:DataCompositionConditionalAppearanceUse e Use DontUse
v 6:DataCompositionFieldPlacement e Auto Horizontally Vertically SpecialColumn Together
v 6:DataCompositionFilterApplicationType e Items Hierarchy HierarchyOnly
v 6:DataCompositionFilterItemsGroupType e AndGroup OrGroup NotGroup
v 6:DataCompositionSettingsItemState e Enabled Disabled DeletedByUser
v 6:DataCompositionSettingsItemViewMode e Normal QuickAccess Inaccessible Auto
o 6:DataParameterValues 3:ParameterValues 0
	3:item 3:ParameterValue
o 6:Filter - 0
	6:item 6:FilterItem 6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string
	6:userSettingPresentation 14:anyType
o 6:FilterItem - 0
o 6:FilterItemComparison 6:FilterItem 0
	6:use 14:boolean 6:left 14:anyType 6:comparisonType 6:DataCompositionComparisonType 6:right 14:anyType
	6:presentation 14:anyType 6:application 6:DataCompositionFilterApplicationType
	6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string 6:userSettingPresentation 14:anyType
o 6:FilterItemGroup 6:FilterItem 0
	6:use 14:boolean 6:groupType 6:DataCompositionFilterItemsGroupType 6:item 6:FilterItem 6:presentation 14:anyType
	6:application 6:DataCompositionFilterApplicationType 6:viewMode 6:DataCompositionSettingsItemViewMode
	6:userSettingID 14:string 6:userSettingPresentation 14:anyType
o 6:GroupItem - 0
o 6:GroupItemAuto 6:GroupItem 0
	6:use 14:boolean
o 6:GroupItemField 6:GroupItem 0
	6:use 14:boolean 6:field 3:Field 6:groupType 3:DataCompositionGroupType
	6:periodAdditionType 3:DataCompositionPeriodAdditionType 6:periodAdditionBegin 14:anyType
	6:periodAdditionEnd 14:anyType
o 6:GroupItems - 0
	6:item 6:GroupItem
o 6:GroupOutputParameterValues 3:ParameterValues 0
	3:item 3:ParameterValue
o 6:Order - 0
	6:item 6:OrderItem 6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string
	6:userSettingPresentation 14:anyType
o 6:OrderItem - 0
o 6:OrderItemAuto 6:OrderItem 0
	6:use 14:boolean
o 6:OrderItemField 6:OrderItem 0
	6:use 14:boolean 6:field 3:Field 6:orderType 3:DataCompositionSortDirection 6:autoOrder 14:boolean
	6:distinctNullValues 14:boolean 6:viewMode 6:DataCompositionSettingsItemViewMode
o 6:SelectedItem - 0
o 6:SelectedItemAuto 6:SelectedItem 0
	6:use 14:boolean
o 6:SelectedItemField 6:SelectedItem 0
	6:use 14:boolean 6:field 3:Field 6:title 14:string 6:lwsTitle 7:LocalStringType
	6:viewMode 6:DataCompositionSettingsItemViewMode
o 6:SelectedItemFolder 6:SelectedItem 0
	6:use 14:boolean 6:field 3:Field 6:title 14:string 6:lwsTitle 7:LocalStringType 6:item 6:SelectedItem
	6:placement 6:DataCompositionFieldPlacement 6:viewMode 6:DataCompositionSettingsItemViewMode
o 6:Selection - 0
	6:item 6:SelectedItem 6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string
	6:userSettingPresentation 14:anyType
o 6:Settings - 0
	6:userFields 6:UserFields 6:selection 6:Selection 6:filter 6:Filter 6:dataParameters 6:DataParameterValues
	6:order 6:Order 6:conditionalAppearance 6:ConditionalAppearance
	6:outputParameters 6:CompositionOutputParameterValues 6:item 6:StructureItem 6:additionalProperties 7:Structure
	6:itemsViewMode 6:DataCompositionSettingsItemViewMode 6:itemsUserSettingID 14:string
	6:itemsUserSettingPresentation 14:anyType
o 6:SettingsParameterValue 3:ParameterValue 0
	3:use 14:boolean 3:parameter 3:Parameter 3:value 14:anyType 3:item 3:ParameterValue
	6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string 6:userSettingPresentation 14:anyType
o 6:SettingsVariant - 0
	6:name 14:string 6:presentation 14:anyType 6:settings 6:Settings
o 6:StructureItem - 0
o 6:StructureItemChart 6:StructureItem 0
	6:use 14:boolean 6:name 14:string 6:point 6:ChartGroup 6:series 6:ChartGroup 6:selection 6:Selection
	6:conditionalAppearance 6:ConditionalAppearance 6:outputParameters 6:ChartOutputParameterValues 6:id 14:string
	6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string 6:userSettingPresentation 14:anyType
	6:pointsViewMode 6:DataCompositionSettingsItemViewMode 6:pointsUserSettingID 14:string
	6:pointsUserSettingPresentation 14:anyType 6:seriesViewMode 6:DataCompositionSettingsItemViewMode
	6:seriesUserSettingID 14:string 6:seriesUserSettingPresentation 14:anyType
o 6:StructureItemGroup 6:StructureItem 0
	6:use 14:boolean 6:name 14:string 6:groupItems 6:GroupItems 6:filter 6:Filter 6:order 6:Order
	6:selection 6:Selection 6:conditionalAppearance 6:ConditionalAppearance
	6:outputParameters 6:GroupOutputParameterValues 6:item 6:StructureItem 6:id 14:string
	6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string 6:userSettingPresentation 14:anyType
	6:itemsViewMode 6:DataCompositionSettingsItemViewMode 6:itemsUserSettingID 14:string
	6:itemsUserSettingPresentation 14:anyType 6:groupState 6:DataCompositionSettingsItemState
o 6:StructureItemNestedObject 6:StructureItem 0
	6:use 14:boolean 6:name 14:string 6:objectID 14:string 6:settings 6:Settings 6:id 14:string
	6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string 6:userSettingPresentation 14:anyType
o 6:StructureItemTable 6:StructureItem 0
	6:use 14:boolean 6:name 14:string 6:column 6:TableGroup 6:row 6:TableGroup 6:selection 6:Selection
	6:conditionalAppearance 6:ConditionalAppearance 6:outputParameters 6:TableOutputParameterValues 6:id 14:string
	6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string 6:userSettingPresentation 14:anyType
	6:columnsViewMode 6:DataCompositionSettingsItemViewMode 6:columnsUserSettingID 14:string
	6:columnsUserSettingPresentation 14:anyType 6:rowsViewMode 6:DataCompositionSettingsItemViewMode
	6:rowsUserSettingID 14:string 6:rowsUserSettingPresentation 14:anyType
o 6:TableGroup - 0
	6:use 14:boolean 6:name 14:string 6:groupItems 6:GroupItems 6:filter 6:Filter 6:order 6:Order
	6:selection 6:Selection 6:conditionalAppearance 6:ConditionalAppearance
	6:outputParameters 6:TableGroupOutputParameterValues 6:item 6:TableGroup 6:id 14:string
	6:viewMode 6:DataCompositionSettingsItemViewMode 6:userSettingID 14:string 6:userSettingPresentation 14:anyType
	6:itemsViewMode 6:DataCompositionSettingsItemViewMode 6:itemsUserSettingID 14:string
	6:itemsUserSettingPresentation 14:anyType 6:groupState 6:DataCompositionSettingsItemState
o 6:TableGroupOutputParameterValues 3:ParameterValues 0
	3:item 3:ParameterValue
o 6:TableOutputParameterValues 3:ParameterValues 0
	3:item 3:ParameterValue
o 6:UserField - 0
	6:use 14:boolean 6:dataPath 14:string 6:title 14:string 6:lwsTitle 7:LocalStringType
o 6:UserFieldCase 6:UserField 0
	6:use 14:boolean 6:dataPath 14:string 6:title 14:string 6:lwsTitle 7:LocalStringType 6:cases 6:Case
o 6:UserFieldExpression 6:UserField 0
	6:use 14:boolean 6:dataPath 14:string 6:title 14:string 6:lwsTitle 7:LocalStringType 6:detailExpression 14:string
	6:detailExpressionPresentation 14:string 6:totalExpression 14:string 6:totalExpressionPresentation 14:string
o 6:UserFields - 0
	6:item 6:UserField
v 7:AllowedLength e Fixed Variable
v 7:AllowedSign e Any Nonnegative
o 7:BinaryDataQualifiers - 0
	7:Length 14:decimal 7:AllowedLength 7:AllowedLength
v 7:DateFractions e Date Time DateTime
o 7:DateQualifiers - 0
	7:DateFractions 7:DateFractions
o 7:LocalStringItemType - 0
	7:lang 14:NMTOKEN 7:content 14:string
o 7:LocalStringType - 0
	7:item 7:LocalStringItemType
o 7:NumberQualifiers - 0
	7:Digits 14:decimal 7:FractionDigits 14:decimal 7:AllowedSign 7:AllowedSign
o 7:StringQualifiers - 0
	7:Length 14:decimal 7:AllowedLength 7:AllowedLength
o 7:Structure - 0
	7:Property 7:
o 7:TypeDescription - 0
	7:Type 14:QName 7:TypeSet 14:QName 7:TypeId 7:UUID 7:NumberQualifiers 7:NumberQualifiers
	7:StringQualifiers 7:StringQualifiers 7:DateQualifiers 7:DateQualifiers
	7:BinaryDataQualifiers 7:BinaryDataQualifiers
v 8:AutoColor e auto
o 8:Font - 0
v 8:FontType e Absolute WindowsFont StyleItem AutoFont
v 8:HorizontalAlign e Left Center Right Justify Auto
o 8:Line - 0
	8:style 8:LineType
v 8:SizeChangeMode e Normal QuickChange
v 8:TextDirection e LeftToRight RightToLeft
v 8:UseOutput e Auto Enable Disable
v 8:VerticalAlign e Top Center Bottom
v 9:Form e Attribute Element Text
o 9:Import - 0
o 9:Model - 0
	9:import 9:Import 9:package 9:Package
o 9:ObjectType 9:Type 0
	9:property 9:Property
o 9:Package - 0
	9:import 9:Import 9:property 9:Property 9:valueType 9:ValueType 9:objectType 9:ObjectType
o 9:Property - 0
	9:typeDef 9:Type
o 9:Type - 0
o 9:ValueType 9:Type 0
	9:typeDef 9:ValueType 9:pattern 14:string 9:enumeration 14:anySimpleType
v 9:Variety e Atomic List Union
v 9:Whitespace e preserve replace collapse
o 10:Area - 0
	10:type 10:SpreadsheetDocumentCellAreaType 10:beginRow 14:decimal 10:endRow 14:decimal 10:beginColumn 14:decimal
	10:endColumn 14:decimal 10:columnsID 7:UUID
o 10:Cell - 0
	10:f 14:decimal 10:tl 7:LocalStringType 10:t 14:string 10:tfl 7:LocalStringType 10:tf 14:string
	10:parameter 14:string 10:v 14:anyType 10:detailParameter 14:string 10:d 14:anyType 10:r 14:decimal
	10:note 10:Drawing 10:control 14:base64Binary 10:pictureParameter 14:string
o 10:Column - 0
	10:formatIndex 14:decimal
o 10:Columns - 0
	10:id 7:UUID 10:formatIndex 14:decimal 10:size 14:decimal 10:columnsItem 10:ColumnsItem
o 10:ColumnsItem - 0
	10:index 14:decimal 10:column 10:Column
o 10:Drawing - 0
	10:drawingType 10:SpreadsheetDocumentDrawingType 10:id 14:decimal 10:formatIndex 14:decimal
	10:text 7:LocalStringType 10:textString 14:string 10:tfl 7:LocalStringType 10:tf 14:string 10:parameter 14:string
	10:value 14:anyType 10:detailParameter 14:string 10:detailValue 14:anyType 10:beginRow 14:decimal
	10:beginRowOffset 14:decimal 10:endRow 14:decimal 10:endRowOffset 14:decimal 10:beginColumn 14:decimal
	10:beginColumnOffset 14:decimal 10:endColumn 14:decimal 10:endColumnOffset 14:decimal 10:autoSize 14:boolean
	10:pictureSize 10:PictureSize 10:zOrder 14:decimal 10:nestedDrawing 10:Drawing 10:object 14:anyType
	10:pictureIndex 14:decimal 10:picture 14:anyType
o 10:DrawingsDataSource - 0
	10:drawingID 14:decimal 10:area 10:Area
v 10:DuplexPrintingType e None FlipPagesLeft FlipPagesUp UsePrinterSettings
o 10:EmbeddedTableItem - 0
	10:id 14:decimal 10:table 14:anyType
o 10:Format - 0
	10:font 14:decimal 10:border 14:decimal 10:leftBorder 14:decimal 10:rightBorder 14:decimal 10:topBorder 14:decimal
	10:bottomBorder 14:decimal 10:borderColor 8:Color 10:height 14:decimal 10:width 14:decimal
	10:autoWidthCalculation 14:boolean 10:widthWeightFactor 14:decimal 10:horizontalAlignment 8:HorizontalAlign
	10:verticalAlignment 8:VerticalAlign 10:textColor 8:Color 10:backColor 8:Color 10:patternColor 8:Color
	10:pattern 10:SpreadsheetDocumentPatternType 10:textPlacement 10:SpreadsheetDocumentTextPlacementType
	10:fillType 10:SpreadsheetDocumentAreaFillType 10:protection 14:boolean 10:hidden 14:boolean
	10:textOrientation 14:decimal 10:detailsUse 10:SpreadsheetDocumentDetailUse 10:bySelectedColumns 14:boolean
	10:markNegatives 14:boolean 10:containsValue 14:boolean 10:valueType 7:TypeDescription 10:format 7:LocalStringType
	10:controlType 7:UUID 10:hyperLink 14:boolean 10:quickDrag 14:boolean 10:autoMarkIncomplete 14:boolean
	10:markIncomplete 14:boolean 10:indent 14:decimal 10:autoIndent 14:decimal 10:editFormat 7:LocalStringType
	10:columnSizeChange 8:SizeChangeMode 10:print 14:boolean 10:drawingBorder 14:decimal
	10:drawingHaveLeftBorder 14:boolean 10:drawingHaveTopBorder 14:boolean 10:drawingHaveRightBorder 14:boolean
	10:drawingHaveBottomBorder 14:boolean 10:mask 7:LocalStringType 10:picIndex 14:decimal
	10:pictureSizeMode 10:PictureSize 10:picHorizontalAlignment 8:HorizontalAlign
	10:picVerticalAlignment 8:VerticalAlign 10:textPosition 10:TextPositionRelativeToPicture 10:leftMargin 14:decimal
	10:topMargin 14:decimal 10:rightMargin 14:decimal 10:bottomMargin 14:decimal
o 10:Group - 0
	10:columnsID 7:UUID 10:b 14:decimal 10:e 14:decimal 10:t 7:LocalStringType 10:o 14:boolean
	10:g 10:SpreadsheetDocumentGroupHeaderPlacement
o 10:Merge - 0
	10:r 14:decimal 10:c 14:decimal 10:h 14:decimal 10:w 14:decimal 10:columnsID 7:UUID
o 10:NamedItem - 0
	10:name 14:string
o 10:NamedItemCells 10:NamedItem 0
	10:name 14:string 10:area 10:Area
o 10:NamedItemDataSource 10:NamedItem 0
	10:name 14:string 10:area 10:Area
o 10:NamedItemDrawing 10:NamedItem 0
	10:name 14:string 10:drawingID 14:decimal
o 10:NamedItemEmbeddedTable 10:NamedItem 0
	10:name 14:string 10:area 10:Area 10:embeddedTableID 14:decimal
o 10:PageBreak - 0
	10:position 14:decimal 10:columnsID 7:UUID
v 10:PageOrientation e Portrait Landscape
v 10:PagePlacementAlternation e Auto DontUse MirrorOnLeft MirrorOnTop
o 10:Picture - 0
	10:index 14:decimal 10:picture 14:anyType
v 10:PictureSize e RealSize Stretch Proportionally Tile AutoSize RealSizeIgnoreScale AutoSizeIgnoreScale ByFontSize
v 10:PrintAccuracy e Auto Accurate
o 10:PrintSettings - 0
	10:pageOrientation 10:PageOrientation 10:scale 14:decimal 10:collate 14:boolean 10:copies 14:decimal
	10:perPage 14:decimal 10:topMargin 14:decimal 10:leftMargin 14:decimal 10:bottomMargin 14:decimal
	10:rightMargin 14:decimal 10:headerSize 14:decimal 10:footerSize 14:decimal 10:fitToPage 14:boolean
	10:blackAndWhite 14:boolean 10:printerName 14:string 10:paper 14:decimal 10:pageSize 14:string
	10:paperSource 14:decimal 10:pageWidth 14:decimal 10:pageHeight 14:decimal 10:printAccuracy 10:PrintAccuracy
	10:duplexType 10:DuplexPrintingType 10:pagePlacementAlternation 10:PagePlacementAlternation
	10:firstPageNumber 14:decimal
o 10:Row - 0
	10:columnsID 7:UUID 10:formatIndex 14:decimal 10:empty 14:boolean 10:c 10:RowCellsItem
o 10:RowCellsItem - 0
	10:i 14:decimal 10:c 10:Cell
o 10:RowsItem - 0
	10:index 14:decimal 10:indexTo 14:decimal 10:row 10:Row
o 10:SpreadsheetDocument - 0
	10:distributedKey 14:string 10:languageSettings 10: 10:languageCode 14:string 10:columns 10:Columns
	10:rowsItem 10:RowsItem 10:drawing 10:Drawing 10:backPicture 14:anyType 10:fixedBackground 14:boolean
	10:leftHeader 10:Cell 10:centerHeader 10:Cell 10:rightHeader 10:Cell 10:leftFooter 10:Cell 10:centerFooter 10:Cell
	10:rightFooter 10:Cell 10:templateMode 14:boolean 10:stepDirection 10:SpreadsheetDocumentStepDirectionType
	10:totalsRight 14:boolean 10:totalsBelow 14:boolean 10:defaultFormatIndex 14:decimal 10:height 14:decimal
	10:vgLevels 14:decimal 10:vgRows 14:decimal 10:vg 10:Group 10:hg 10:Group 10:verticalPageBreak 10:PageBreak
	10:horizontalPageBreak 10:PageBreak 10:merge 10:Merge 10:verticalUnmerge 10:Merge 10:horizontalUnmerge 10:Merge
	10:namedItem 10:NamedItem 10:printSettingsName 14:string 10:printSettings 10:PrintSettings 10:printArea 10:Area
	10:repeatRows 10:Area 10:repeatColumns 10:Area 10:drawingDataSource 10:DrawingsDataSource
	10:groupsBackColor 8:Color 10:groupsColor 8:Color 10:headersBackColor 8:Color 10:headersColor 8:Color
	10:saveViewSettings 14:boolean 10:viewSettings 10:ViewSettings 10:embeddedTable 10:EmbeddedTableItem 10:line 8:Line
	10:font 8:Font 10:format 10:Format 10:picture 10:Picture 10:usedFileName 14:string 10:output 8:UseOutput
	10:nextInsertionRow 14:decimal 10:nextInsertionCol 14:decimal 10:readOnly 14:boolean 10:protection 14:boolean
	10:baseSheet 10:SpreadsheetDocument 10:extensionMethod 10:SpreadsheetDocumentExtensionAlgorithm
	10:isCompactMode 14:boolean 10:originalSheet 10:SpreadsheetDocument 10:textDirection 8:TextDirection
	10:savedPicturesDensity 10:SpreadsheetDocumentSavedPicturesDensity
v 10:SpreadsheetDocumentAreaFillType e Text Parameter Template
v 10:SpreadsheetDocumentCellAreaType e Table Rows Columns Rectangle
v 10:SpreadsheetDocumentDetailUse e Cell Row WithoutProcessing
v 10:SpreadsheetDocumentDrawingType e Line Rectangle Text Ellipse Picture Object Group Chart GanttChart PivotChart
	Dendrogram GeographicalSchema Control Comment
v 10:SpreadsheetDocumentExtensionAlgorithm e Replace Merge
v 10:SpreadsheetDocumentGroupHeaderPlacement e Auto Begin End
v 10:SpreadsheetDocumentPatternType e WithoutPattern Solid Pattern1 Pattern2 Pattern3 Pattern4 Pattern5 Pattern6
	Pattern7 Pattern8 Pattern9 Pattern10 Pattern11 Pattern12 Pattern13 Pattern14 Pattern15 Pattern16 Pattern17
v 10:SpreadsheetDocumentSavedPicturesDensity e Original High Medium Low
v 10:SpreadsheetDocumentStepDirectionType e ByRows ByColumns WithoutMove
v 10:SpreadsheetDocumentTextPlacementType e Auto Cut Block Wrap
v 10:TextPositionRelativeToPicture e Left Right Top Bottom OnTop Auto
o 10:ViewSettings - 0
	10:currentColumn 14:decimal 10:currentRow 14:decimal 10:scale 14:decimal 10:showGrid 14:boolean
	10:showHeaders 14:boolean 10:showNames 14:boolean 10:showGroups 14:boolean 10:showGroupsText 14:boolean
	10:showPageBreaks 14:boolean 10:blackAndWhite 14:boolean 10:fixedColumn 14:decimal 10:fixedColumnRow 14:decimal
	10:fixedRow 14:decimal 10:fixationPointColumn 14:decimal 10:fixationPointRow 14:decimal
	10:topFixationPointColumn 14:decimal 10:topFixationPointRow 14:decimal 10:screenBeginPointColumn 14:decimal
	10:screenBeginPointRow 14:decimal 10:showNamedRowsAndColumns 14:boolean 10:showNamedRowsAndColumnsText 14:boolean
	10:currentLanguage 14:string 10:showComments 14:boolean 10:selection 10:Area 10:selectedDrawing 14:decimal
o 11:CellAppearance 3:ParameterValues 0
	3:item 3:ParameterValue
o 12:FieldAppearance 3:ParameterValues 0
	3:item 3:ParameterValue
o 13:FormattedStringType 7:LocalStringType 0
	7:item 7:LocalStringItemType
v 14:boolean b
v 14:decimal n
v 14:integer i
v 14:nonNegativeInteger i
v 14:positiveInteger i
v 14:unsignedInt i
v 14:unsignedLong i
k 0:AppearanceTemplateArea 0:AppearanceTemplateAreaItem 1:AreaTemplate 1:AreaTemplateItem 1:ChartGroupTemplate
	1:ChartResourceTemplate 1:ChartTemplate 1:DocumentAreaTemplate 1:Field 1:TableCell 1:TableRow 1:TemplateItem
	1:ValueCollectionCell 1:ValueCollectionHeaderCell 1:ValueCollectionHeaderTemplate 1:ValueCollectionTemplate
	2:Expression 3:ChoiceParameter 3:ChoiceParameterLink 3:ChoiceParameterLinks 3:ChoiceParameters
	3:DataCompositionFieldsTitleType 3:DataCompositionTextPlacementType 3:DataCompositionTotalPlacement
	3:DesignTimeValue 3:Field 3:ID 3:Parameter 3:TypeLink 4:DetailsID 4:DetailsInformation 4:DetailsItem
	4:DetailsItemFields 4:DetailsItemGroup 4:DetailsProcessDescription 4:FieldValue 6:AvailableFieldUseRestriction
	6:AvailableFieldUseRestrictions 6:AvailableFields 6:AvailableParameterUseRestriction
	6:AvailableParameterUseRestrictions 6:AvailableSettingsSource 6:DataCompositionAttributesPlacement
	6:DataCompositionChartLegendPlacement 6:DataCompositionDataRelevanceOutputType
	6:DataCompositionDatabaseCopyOutputType 6:DataCompositionFixation 6:DataCompositionGroupFieldsPlacement
	6:DataCompositionGroupPlacement 6:DataCompositionGroupTemplateType 6:DataCompositionGroupUseVariant
	6:DataCompositionPictureOutputType 6:DataCompositionResourcesAutoPosition 6:DataCompositionResourcesPlacement
	6:DataCompositionResourcesPlacementInChart 6:DataCompositionSettingsViewMode 6:DataCompositionTextOutputType
	6:SaveDataCompositionAppearance 6:SettingStructure 6:SettingsComposer 6:UserSettings 7:Array 7:CompositeID
	7:DataFillError 7:DataFillErrors 7:ErrorCategory 7:Exception 7:FileDragMode 7:FillCheckErrorStatus 7:FillChecking
	7:FixedArray 7:FixedMap 7:FixedStructure 7:GenericException 7:KeyAndValue 7:LocalFormattedStringType
	7:MainClientApplicationWindowMode 7:Map 7:Null 7:ObjectVersion 7:StandardBeginningDate
	7:StandardBeginningDateVariant 7:StandardPeriod 7:StandardPeriodVariant 7:Type 7:UUID 7:ValueListItemType
	7:ValueListType 7:ValueStorage 7:ValueTable 7:ValueTableColumn 7:ValueTableIndex 7:ValueTableRow 7:ValueTree
	7:ValueTreeColumn 7:ValueTreeRow 8:AbsoluteColor 8:AbstractRef 8:AutoSeriesSeparation 8:Border 8:BorderType
	8:ChartColorPalette 8:ChartLabelType 8:ChartLabelsOrientation 8:ChartLineType 8:ChartType 8:Color
	8:ControlBorderType 8:FormattedString 8:GaugeChartQualityBand 8:GaugeChartQualityBands 8:GeographicalSchemeLineType
	8:Key 8:LineType 8:Picture 8:PictureFormat 8:PictureRef 8:PivotChartType 8:ShortCutType
	8:SpreadsheetDocumentCellLineType 8:SpreadsheetDocumentDrawingLineType 8:StyleRef 8:TextEncoding 9:MemberTypes
	10:ChangedCell 10:ChangedCellItem 10:ChangedRow 10:ChangedRowItem 10:Changes 10:DimensionAttributePlacementType
	10:DimensionPlacementType 10:MoxelImageMap 10:MoxelImageMapItem 10:NamedItemType 10:NewComplexType 10:PivotTable
	10:PivotTableLinesShowType 10:Rows 10:SpreadsheetDocumentFileType 10:SpreadsheetDocumentPointerType
	10:StandardAppearance 11:DataPart 11:DataPartCellDescription 11:DataPartRow 11:DataPartRowDescription
	11:DataPartRowsCollection 11:DynamicListKeyType 11:KeyFieldValue 11:RowKey 12:ULLegacyDCSCATFieldWithName
	12:ULSortTuple 13:AdjustableBoolean 13:AdjustableBooleanItemType 13:AliasedStringType 13:CharacteristicTypes
	13:CharacteristicValues 13:CharacteristicsDescription 13:CharacteristicsDescriptions 13:ChoiceParameterLink
	13:ChoiceParameterLinks 13:CommonAttributeContent 13:CommonAttributeContentItem 13:ContainedObject 13:DataPath
	13:DesignTimeRef 13:EntityWithVersion 13:EventName 13:ExtendedProperty 13:ExternalProperty 13:FiedlRef 13:FieldList
	13:FlagType 13:FuncOptionContentType 13:GeneratedType 13:IncludeInCommandCategoriesType 13:InternalInfo
	13:MDListType 13:MDMethodRef 13:MDObjectRef 13:Picture 13:Point 13:PropertyState 13:Rect 13:ReferenceType
	13:ShortCutType 13:Size 13:StandardAttributeDescription 13:StandardAttributeDescriptions
	13:StandardTabularSectionDescription 13:StandardTabularSectionDescriptions 13:TypeLink 13:ValueList
	13:ValueListItem 14:ENTITIES 14:ENTITY 14:ID 14:IDREF 14:IDREFS 14:NCName 14:NMTOKEN 14:NMTOKENS 14:NOTATION
	14:Name 14:QName 14:all 14:allNNI 14:annotated 14:anySimpleType 14:anyType 14:anyURI 14:attribute 14:attributeGroup
	14:attributeGroupRef 14:base64Binary 14:blockSet 14:byte 14:complexRestrictionType 14:complexType 14:date
	14:dateTime 14:derivationControl 14:derivationSet 14:double 14:duration 14:element 14:explicitGroup
	14:extensionType 14:facet 14:float 14:formChoice 14:fullDerivationSet 14:gDay 14:gMonth 14:gMonthDay 14:gYear
	14:gYearMonth 14:group 14:groupRef 14:hexBinary 14:int 14:keybase 14:language 14:localComplexType 14:localElement
	14:localSimpleType 14:long 14:namedAttributeGroup 14:namedGroup 14:namespaceList 14:narrowMaxMin 14:negativeInteger
	14:noFixedFacet 14:nonPositiveInteger 14:normalizedString 14:numFacet 14:openAttrs 14:public 14:realGroup
	14:reducedDerivationControl 14:restrictionType 14:short 14:simpleDerivationSet 14:simpleExplicitGroup
	14:simpleExtensionType 14:simpleRestrictionType 14:simpleType 14:string 14:time 14:token 14:topLevelAttribute
	14:topLevelComplexType 14:topLevelElement 14:topLevelSimpleType 14:typeDerivationControl 14:unsignedByte
	14:unsignedShort 14:wildcard
`
